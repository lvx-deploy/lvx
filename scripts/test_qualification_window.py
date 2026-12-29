import contextlib
from datetime import datetime, timedelta, timezone
import importlib.util
import io
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("qualification_window", Path(__file__).with_name("qualification_window.py"))
window = importlib.util.module_from_spec(spec)
spec.loader.exec_module(window)


class WorkWindowTests(unittest.TestCase):
    def test_private_checkpoint_status(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            path = directory / "campaign.json"
            path.write_text('{"Savepoint":{"Active":{"Passed":[{}],"Benchmark":{"Cells":[{},{}],"Command":"private-id"}}}}')
            path.chmod(0o600)
            output = io.StringIO()
            with contextlib.redirect_stdout(output):
                window.checkpoint_status(directory / "continuation-test")
            self.assertIn("2 of 5 benchmark cells", output.getvalue())
            self.assertNotIn("private-id", output.getvalue())
            for payload, expected in [
                ('{"Reason":"project teardown","Change":{"Phase":"inventory pending"}}', "Cleanup only"),
                ('{"Active":{"Scale":{"Phase":"rebalance restored"}}}', "rebalance restored"),
                ('{"Active":{"Media":{"Phase":"checked","Run":"private-id"}}}', "checked"),
            ]:
                path.write_text('{"Savepoint":' + payload + '}')
                output = io.StringIO()
                with contextlib.redirect_stdout(output):
                    window.checkpoint_status(directory)
                self.assertIn(expected, output.getvalue())
                self.assertNotIn("private-id", output.getvalue())
            path.write_text('{"Savepoint":{"Active":{"Scale":{"Phase":"private-id"}}}}')
            with self.assertRaises(ValueError), contextlib.redirect_stdout(io.StringIO()):
                window.checkpoint_status(directory)
            path.chmod(0o644)
            with self.assertRaises(ValueError):
                window.checkpoint_status(directory)

    def setUp(self):
        self.start = datetime.now(timezone.utc).replace(microsecond=0) - timedelta(seconds=2)
        self.settings = {
            "STARTED_UTC": self.stamp(0), "DEADLINE_UTC": self.stamp(420),
            "APPROVED_MINUTES": "420", "CLEANUP_MINUTES": "120",
            "FIXED_CENTS": "1500", "HOURLY_CENTS": "350",
            "RESERVE_CENTS": "1000", "CEILING_USD": "50",
        }

    def stamp(self, minutes):
        return (self.start + timedelta(minutes=minutes)).strftime("%Y-%m-%dT%H:%M:%SZ")

    def check(self):
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            window.check({window.PREFIX + k: v for k, v in self.settings.items()})
        return output.getvalue()

    def test_optional_limits(self):
        self.settings["UNCAPPED"] = "1"
        with self.assertRaises(ValueError):
            self.check()
        del self.settings["CEILING_USD"]
        self.assertIn("No spending ceiling", self.check())
        del self.settings["DEADLINE_UTC"]
        with self.assertRaises(ValueError):
            self.check()
        del self.settings["APPROVED_MINUTES"]
        self.assertIn("No work deadline", self.check())
        self.settings["UNCAPPED"] = "yes"
        with self.assertRaises(ValueError):
            self.check()

    def test_full_window_and_reserve(self):
        report = self.check()
        for token in ("420 minutes", "120 minutes", "$10.00", "$49.50", "ceiling $50", "8m 34s extra"):
            self.assertIn(token, report)

    def test_completion_uses_budget(self):
        del self.settings["APPROVED_MINUTES"]
        del self.settings["DEADLINE_UTC"]
        cutoff = self.start + timedelta(seconds=25704)
        self.assertIn("Run to completion. Estimated spending cutoff " + cutoff.strftime("%Y-%m-%dT%H:%M:%SZ"), self.check())
        for ceiling in ("none", "25", "0", ""):
            self.settings["CEILING_USD"] = ceiling
            with self.assertRaises(ValueError):
                self.check()
        self.settings.update(CEILING_USD="50", APPROVED_MINUTES="420")
        with self.assertRaises(ValueError):
            self.check()

    def test_no_room_to_extend(self):
        self.settings["FIXED_CENTS"] = "1550"
        self.assertIn("0m 0s extra", self.check())
        self.settings.update(CEILING_USD="1000", APPROVED_MINUTES="1440", DEADLINE_UTC=self.stamp(1440))
        self.assertIn("0m 0s extra", self.check())

    def test_reject_mismatch_and_unsafe_costs(self):
        for key, value in [
            ("DEADLINE_UTC", self.stamp(230)), ("DEADLINE_UTC", self.stamp(421)),
            ("APPROVED_MINUTES", ""), ("APPROVED_MINUTES", "0"),
            ("CEILING_USD", "49"), ("HOURLY_CENTS", "3510"),
            ("RESERVE_CENTS", "0"), ("CLEANUP_MINUTES", "721"),
        ]:
            with self.subTest(key=key, value=value):
                old = self.settings[key]
                self.settings[key] = value
                with self.assertRaises(ValueError):
                    self.check()
                self.settings[key] = old

    def test_expired_window(self):
        self.settings.update(STARTED_UTC=self.stamp(-420), DEADLINE_UTC=self.stamp(0))
        with self.assertRaisesRegex(ValueError, "not active"):
            self.check()

    def test_private_window_only(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            target = folder / "target"
            target.write_text('{"RunID":"' + "a" * 32 + '"}')
            target.chmod(0o600)
            record = folder / "work-window.json"
            record.symlink_to(target)
            with self.assertRaises(ValueError):
                window.read_record(folder)
            record.unlink()
            target.rename(record)
            record.chmod(0o644)
            with self.assertRaises(ValueError):
                window.read_record(folder)


if __name__ == "__main__":
    unittest.main()
