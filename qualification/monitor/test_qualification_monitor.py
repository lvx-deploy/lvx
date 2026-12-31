from datetime import timedelta
import json
from pathlib import Path
import tempfile
import unittest

from . import qualification_monitor as monitor


def write(path, obj):
    path.write_text(json.dumps(obj), encoding="utf-8")
    path.chmod(0o600)


def append(directory, second, step, status):
    path = directory / "progress.jsonl"
    with path.open("a") as stream:
        stream.write(json.dumps(dict(step=step, status=status, time=f"2026-12-10T12:00:{second:02}Z")) + "\n")
    path.chmod(0o600)


class SupervisorTests(unittest.TestCase):
    def test_before_bootstrap_and_after_continuation(self):
        from qualification.scripts.lifecycle import Attempt
        from datetime import datetime, timezone
        with tempfile.TemporaryDirectory() as name:
            root = Path(name).resolve()
            run = root / "vllm-0.36.0" / "a" / "private"
            for parent in (run.parent.parent, run.parent, run):
                parent.mkdir(0o700)
            with Attempt(run, "run") as first:
                with first.phase("bootstrap", owner="maintainer"):
                    now = datetime.now(timezone.utc)
                    self.assertEqual(monitor.choose(root, now), run)
                    text = monitor.render(monitor.read_run(run), now)
                    self.assertIn("bootstrap", text)
                    self.assertIn("STALE", monitor.render(monitor.read_run(run), now + timedelta(seconds=31)))
                    with self.assertRaises(BlockingIOError):
                        with Attempt(run, "recover"):
                            self.fail("allowed another writer")
                first.event("pre-deletion audit", "FAIL")
            with Attempt(run, "cleanup") as second:
                second.event("independent inventory clean", "PASS")
            data = monitor.read_run(run)
            self.assertNotEqual(first.state["invocation"], second.state["invocation"])
            timeline = "\n".join(monitor.timeline(data))
            self.assertIn("pre-deletion audit", timeline)
            self.assertIn("independent inventory clean", timeline)
            self.assertEqual(len(data["events"]), second.state["sequence"])
            self.assertEqual(monitor.choose(root, now, True), run)


class MonitorTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.now = monitor.stamp("2026-12-10T12:00:30Z")
        self.run = self.root / "vllm-0.36.0" / "a-b" / "run"
        for directory in [self.run.parent.parent, self.run.parent, self.run]:
            directory.mkdir(0o700)
        self.window = self.run / "evidence"
        self.window.mkdir(0o700)
        (self.window / "a").mkdir(0o700)
        write(self.run / "workspace.json", dict(mode="campaign", rows=["a", "b"]))
        write(self.run / "manifest.json", dict(runtime_version="v0.36.0", rows=[
            dict(id=row, purpose="representative-workload", reasoning_probe=True, media_probe=True)
            for row in ("a", "b")]))
        self.record = dict(RunID="b"*32, Active=True, Requested="", Deadline="2026-12-10T15:00:00Z",
                           Initial=dict(Started="2026-12-10T12:00:00Z", Completion=True,
                                        FixedEnvelopeCents=100, HourlyEnvelopeCents=360,
                                        CeilingCents=5000, CleanupReserveCents=1000))
        self.pulse = dict(RunID=self.record["RunID"], Finished=False, Region="us-east-1",
                          At="2026-12-10T12:00:25Z", Checked="2026-12-10T12:00:01Z",
                          Access="verified", SSOExpires="2026-12-10T12:10:00Z")
        write(self.window / "work-window.json", self.record)
        write(self.window / "heartbeat.json", self.pulse)
        self.campaign = dict(Setup="PASS", Builds="IN PROGRESS", Teardown="NOT RUN",
                             Rows=[dict(ID="a", Status="IN PROGRESS"), dict(ID="b", Status="NOT RUN")],
                             Phases=[dict(Name="image build and resume", Status="IN PROGRESS", Rows=["b"])],
                             Savepoint=dict(Reason="active service", Active=dict(
                                 Row="a", Passed=[{}, {}], Prefetch=dict(Row="b", Build=["private-id"]),
                                 Benchmark=dict(Command="private-command", Cells=[{}]))))
        write(self.window / "campaign.json", self.campaign)

    def view(self):
        return monitor.render(monitor.read_run(self.run), self.now)

    def test_isolated_diagnostic_counts_only_its_own_checks(self):
        write(self.run / "workspace.json", dict(mode="isolated", rows=["a"]))
        write(self.run / "binding.json", dict(diagnostic=True))
        append(self.window, 10, "image build and resume", "PASS")
        self.assertIn("DIAGNOSTIC 1/?", " ".join(self.view().split()))
        checks = [dict(ID="build", Status="PASS"), dict(ID="cleanup", Status="PASS")]
        write(self.window / "results.json", dict(diagnostic=True, results=checks))
        self.assertIn("DIAGNOSTIC 2/2", " ".join(self.view().split()))
        checks[0]["Status"] = "FAIL"
        write(self.window / "results.json", dict(diagnostic=True, results=checks))
        self.assertIn("DIAGNOSTIC 1/2", " ".join(self.view().split()))
        write(self.run / "binding.json", {})
        write(self.window / "results.json", dict(results=checks))
        self.assertIn("INCOMPLETE 1/18", " ".join(self.view().split()))

    def test_reset_preserves_checks_completed_before_recovery(self):
        append(self.window / "a", 10, "two-instance overlap", "PASS")
        self.campaign["Savepoint"] = dict(Reason="row removal", Change=dict(
            Phase="reset planned", Row="a", Passed=[{}] * 11))
        write(self.window / "campaign.json", self.campaign)
        rows = [line.split() for line in self.view().splitlines() if line.startswith(("a ", "b "))]
        self.assertEqual([(r[0], r[-1]) for r in rows], [("a", "11/12"), ("b", "0/12")])

    def test_overlapping_work_and_read_only_view(self):
        append(self.window / "a", 10, "regional workload measurement", "RUNNING")
        append(self.window, 5, "image build and resume b", "RUNNING")
        append(self.window, 15, "benchmark cell 1", "PASS")
        before = {p: p.read_bytes() for p in self.root.rglob("*") if p.is_file()}
        text = self.view()
        for label in ["2/12", "1/5", "CHECK LOGIN", "00:00:20  a", "00:00:25  campaign",
                      "heartbeat 00:00:05", "11.03", "worker recorded for b"]:
            self.assertIn(label, text)
        self.assertNotIn("private-", text)
        self.assertLess(text.index("12:00:05"), text.index("12:00:10"))
        self.assertEqual(before, {p: p.read_bytes() for p in self.root.rglob("*") if p.is_file()})

    def test_discovery_during_cleanup_and_stale_or_finished(self):
        write(self.window / "work-window.json", dict(self.record, Active=False, Requested="abort"))
        write(self.window / "campaign.json", dict(self.campaign, Teardown="IN PROGRESS"))
        self.assertEqual(monitor.choose(self.root, self.now), self.run)
        self.assertIn("Finishing", self.view())
        self.assertIn("abort requested", self.view())
        self.now += timedelta(minutes=2)
        self.assertIn("STALE", self.view())
        with self.assertRaises(SystemExit):
            monitor.choose(self.root, self.now)
        write(self.window / "heartbeat.json", dict(self.pulse, Finished=True))
        self.assertIn("Stopped at an unverified checkpoint", self.view())
        self.assertEqual(monitor.choose(self.root, self.now, latest=True), self.run)

    def test_resume_and_pause(self):
        append(self.window / "a", 1, "previous step", "RUNNING")
        continuation = self.window / "continuation-a"
        continuation.mkdir(0o700)
        initial = dict(self.record["Initial"], Started="2026-12-10T12:00:15Z", Uncapped=True)
        write(continuation / "work-window.json", dict(self.record, Initial=initial, RunID="d"*32))
        write(continuation / "heartbeat.json", dict(self.pulse, RunID="d"*32))
        append(continuation, 21, "active service", "RECORDED")
        self.assertEqual(monitor.invocation(self.run), continuation)
        self.assertIn("uncapped", self.view())
        self.assertIn("previous step", self.view())
        self.assertNotIn("LAST OPEN OPERATIONS", self.view())
        write(self.window / "campaign.json", dict(self.campaign, Pause=dict(Reason="operator requested")))
        self.assertIn("Verified idle pause", self.view())

    def test_ambiguous_run(self):
        other = self.run.parent / "other"
        other.mkdir(0o700)
        directory = other / "evidence"
        directory.mkdir(0o700)
        write(directory / "work-window.json", dict(self.record, RunID="a"*32))
        with self.assertRaisesRegex(SystemExit, "Multiple"):
            monitor.choose(self.root, self.now)

    def test_partial_line_and_terminal_escape(self):
        append(self.window, 14, "step\x1b[2J", "RUNNING")
        with (self.window / "progress.jsonl").open("ab") as stream:
            stream.write(b'{"step":')
        self.assertNotIn("\x1b", self.view())
        self.assertIn("step?", self.view())

    def test_mismatched_heartbeat_and_unsafe_files(self):
        write(self.window / "heartbeat.json", dict(self.pulse, RunID="0"*32))
        with self.assertRaises(ValueError):
            self.view()
        (self.window / "heartbeat.json").unlink()
        self.assertIn("No heartbeat", self.view())
        (self.window / "progress.jsonl").symlink_to(self.window / "campaign.json")
        with self.assertRaises(ValueError):
            self.view()
        (self.window / "campaign.json").chmod(0o644)
        with self.assertRaises(ValueError):
            self.view()

    def test_runner_nanoseconds(self):
        self.assertEqual(monitor.stamp("2026-12-10T12:00:30.123456789Z").microsecond, 123456)

    def test_unsized_terminal(self):
        from unittest.mock import patch
        import contextlib
        import io
        import os
        output = io.StringIO()
        with patch("sys.argv", ["watch", str(self.run)]), patch.object(output, "isatty", return_value=True), \
                patch.object(monitor.shutil, "get_terminal_size", return_value=os.terminal_size((0, 0))), \
                patch.object(monitor.time, "sleep", side_effect=KeyboardInterrupt), contextlib.redirect_stdout(output):
            self.assertEqual(monitor.main(), 0)
        self.assertIn("Teardown NOT RUN", output.getvalue())
        self.assertIn("active service", output.getvalue())

    def test_isolated(self):
        write(self.run / "workspace.json", dict(mode="isolated", rows=["a"]))
        append(self.window, 3, "image build and resume", "RUNNING")
        self.assertIn("00:00:27  a", self.view())
        self.assertNotIn("Concurrent image", self.view())


if __name__ == "__main__":
    unittest.main()
