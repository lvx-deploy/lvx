import importlib.util
import json
import os
from pathlib import Path
import plistlib
import subprocess
import tempfile
import time
import unittest
from unittest.mock import patch, Mock

spec = importlib.util.spec_from_file_location("recovery", Path(__file__).with_name("qualification_recovery.py"))
runner = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runner)


class RecoveryTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        self.r = object.__new__(runner.Recovery)
        self.r.root = root
        self.r.state = root
        self.r.sheet = root / "sheet"
        self.r.journal = root / "watch.jsonl"
        self.r.progress = root / "progress.jsonl"
        self.r.start = int(time.time())
        self.r.data = {"candidate": "reviewed"}
        self.r.settings = {runner.PREFIX + k: "bound" for k in runner.BINDINGS}
        self.r.settings.update({runner.PREFIX + k: v for k, v in runner.LIMITS.items()})
        self.r.settings[runner.PREFIX + "EXPECT_REGION"] = "us-east-1"
        self.lease = (root / "worker").open("wb")
        self.addCleanup(self.lease.close)

    def step(self, name, status):
        self.r.progress.write_text(json.dumps({"step": name, "status": status}) + "\n")

    def test_relative_sheet_path_preserves_private_binding(self):
        root = self.r.root.resolve()
        source = root / "candidate"
        source.mkdir()
        (root / "evidence").mkdir(mode=0o700)
        self.r.settings[runner.PREFIX + "WORKLOAD_EVIDENCE_DIR"] = str(root / "evidence")
        self.r.sheet.write_text(json.dumps(dict(self.r.data, settings=self.r.settings,
                                               runner=runner.PRIMARY, work_hours=8,
                                               candidate_directory=str(source))))
        self.r.sheet.chmod(0o600)
        with patch.object(runner, "SOURCE", source):
            self.assertEqual(runner.Recovery(source / "../sheet").sheet, self.r.sheet.resolve())

    def test_scope_and_approval(self):
        runner.validate(self.r.settings)
        for key, value in [("MAX_GPU_INSTANCES", "2"), ("WORKLOAD_ROW", "other"),
                           ("WORKLOAD_CEILING_USD", "51"), ("WORKLOAD_RESERVE_CENTS", "0"),
                           ("RUN_INFERENCE_RECOVERY", "1"), ("EXPECT_REGION", "us-west-1")]:
            with self.assertRaises(ValueError):
                runner.validate(dict(self.r.settings, **{runner.PREFIX + key: value}))
        for approval in (None, "stale"):
            with self.assertRaises(ValueError):
                self.r.run(approval)

    def test_no_live_gates_in_job_or_primary_credentials_in_cleanup(self):
        with patch.dict(os.environ, {"DOCKER_HUB_TOKEN": "sensitive", "AWS_ACCESS_KEY_ID": "sensitive"}):
            env = self.r.environment(True)
            self.assertEqual(env[runner.PREFIX + "RUN_RECOVERY_CLEANUP"], "1")
            self.assertNotIn(runner.PREFIX + "RUN_INFERENCE_RECOVERY", env)
            self.assertNotIn("sensitive", env.values())
            plist = plistlib.dumps(runner.job("example", self.r.sheet))
            self.assertNotIn(b"LVX_E2E", plist)
            self.assertNotIn(b"sensitive", plist)

    def test_approved_region_is_bound_for_primary_and_cleanup(self):
        self.r.data["checksums"] = []
        child_environment = Mock(side_effect=lambda config, env, docker, hf: env)
        helpers = {"load_config": Mock(return_value={"region": "us-east-1"}),
                   "child_environment": child_environment}
        with patch.object(runner.runpy, "run_path", return_value=helpers), \
                patch.object(subprocess, "check_output", return_value=b"{}"):
            for region in ("us-east-1", "us-east-2", "us-west-2"):
                with self.subTest(region=region):
                    self.r.settings[runner.PREFIX + "EXPECT_REGION"] = region
                    runner.validate(self.r.settings)
                    self.assertEqual(self.r.environment(False)["AWS_REGION"], region)
                    self.assertEqual(child_environment.call_args.args[0]["region"], region)
                    self.assertEqual(self.r.environment(True)["AWS_REGION"], region)

    def test_preflight_failure_or_completed_cleanup_does_not_delete(self):
        self.r.fallback = Mock(side_effect=AssertionError("unexpected fallback"))
        self.assertEqual(self.r.supervise(self.lease), "stopped before first step")
        self.step(runner.FINAL_STEP, "PASS")
        self.assertEqual(self.r.supervise(self.lease), "scenario cleanup verified")

    def test_crash_releases_lease_and_only_requests_cleanup(self):
        self.step("retry", "RUNNING")
        with (self.r.root / "worker").open("rb") as parent:
            self.assertTrue(runner.acquire(parent))
            child = subprocess.Popen(["/bin/sleep", "30"], pass_fds=(parent.fileno(),))
        try:
            self.assertFalse(runner.acquire(self.lease))
        finally:
            child.kill()
            child.wait()
        self.r.fallback = Mock(return_value=True)
        self.assertEqual(self.r.supervise(self.lease), "fallback cleanup verified")
        self.r.fallback.assert_called_once()
        self.assertLessEqual(self.r.fallback.call_args.args[1], time.time() + 7200)

    def test_overdue_work_and_cleanup_are_distinct(self):
        self.r.start -= 8 * 3600 + 90
        self.r.stop_worker = Mock()
        self.r.fallback = Mock(return_value=False)
        for step in ("provision", runner.FINAL_STEP):
            self.step(step, "RUNNING")
            with patch.object(runner, "acquire", side_effect=[False, True]), patch.object(runner.time, "sleep"):
                self.assertEqual(self.r.supervise(self.lease), "manual review required")
        self.r.stop_worker.assert_called_once()

    def test_never_start_without_watchdog_ready(self):
        self.r.state = self.r.root / "supervision"
        self.r.verify = Mock()
        self.r.environment = Mock(return_value={})
        self.r.spawn = Mock()
        with patch.object(subprocess, "run"), patch.object(runner.time, "sleep"), self.assertRaises(RuntimeError):
            self.r.run("reviewed")
        self.r.spawn.assert_not_called()

    def test_skips_do_not_pass_and_expired_window_cannot_start_cleanup(self):
        log = self.r.root / "cleanup-0.log"
        log.write_text("--- SKIP: " + runner.CLEANUP + " (0.0s)\nPASS\n")
        self.r.spawn = Mock()
        self.assertFalse(self.r.fallback(self.lease, time.time() - 1))
        self.r.spawn.assert_not_called()
        log.write_text("--- PASS: " + runner.CLEANUP + " (0.1s)\n")
        self.assertTrue(self.r.fallback(self.lease, time.time() + 1))
        self.r.spawn.assert_not_called()


if __name__ == "__main__":
    unittest.main()
