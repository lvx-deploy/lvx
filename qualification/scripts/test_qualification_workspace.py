import hashlib
import json
from pathlib import Path
import tempfile
import unittest

from .qualification_workspace import git, prepare


class WorkspaceTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.source = self.root / "source with spaces"
        self.source.mkdir()
        git(self.source, "init", "--quiet")
        self.manifest = Path("qualification/campaigns/vllm-0.36.0.json")
        data = (Path(__file__).resolve().parents[2] / self.manifest).read_bytes()
        (self.source / self.manifest).parent.mkdir(parents=True)
        (self.source / self.manifest).write_bytes(data)
        git(self.source, "add", ".")
        git(self.source, "-c", "user.email=test@example.org", "-c", "user.name=Test",
            "commit", "--quiet", "--no-gpg-sign", "-m", "fixture")

    def test_historical_manifest_and_conflict(self):
        old = self.source / "test/e2e/testdata/qualification/campaigns" / self.manifest.name
        old.parent.mkdir(parents=True)
        current = self.source / self.manifest
        current.rename(old)
        def commit():
            git(self.source, "add", ".")
            git(self.source, "-c", "user.email=test@example.org", "-c", "user.name=Test",
                "commit", "--quiet", "--no-gpg-sign", "-m", "move")
        commit()
        run = prepare(self.source, "isolated", "0.36.0", ["regression"])
        original = old.read_bytes()
        self.assertEqual((run / "manifest.json").read_bytes(), original)
        current.write_bytes(original + b" ")
        commit()
        with self.assertRaisesRegex(ValueError, "conflicting"):
            prepare(self.source, "isolated", "0.36.0", ["regression"])
        self.assertEqual((run / "manifest.json").read_bytes(), original)

    def test_independent_runner_and_candidate(self):
        from .freeze import freeze, verify, BINARIES
        previous = git(self.source, "rev-parse", "HEAD")
        (self.source / "runner.py").write_text("# runner change")
        git(self.source, "add", ".")
        git(self.source, "-c", "user.email=test@example.org", "-c", "user.name=Test",
            "commit", "--quiet", "--no-gpg-sign", "-m", "runner")
        run = prepare(self.source, "campaign", "0.36.0", ["large"], previous)
        def build(folder):
            for name in BINARIES:
                (folder / name).write_bytes(name.encode())
        identity = freeze(run, self.source, build)
        self.assertNotEqual(identity["runner"], identity["candidate"])
        self.assertEqual(identity["candidate"], previous)
        for name in (*BINARIES, "manifest.json", "workspace.json", "runner/runner.py"):
            path = run / name
            original = path.read_bytes()
            path.write_bytes(original + b" ")
            with self.assertRaises(ValueError):
                verify(run)
            path.write_bytes(original)
        self.assertEqual(verify(run), identity)

    def test_workspace(self):
        for mode, rows, report in (("campaign", ["general-g5", "general-g6"], "campaign.json"),
                                   ("isolated", ["regression"], "results.json")):
            with self.subTest(mode=mode):
                run = prepare(self.source, mode, "0.36.0", rows)
                self.assertEqual(run.parent, self.root / "qualification-evidence/vllm-0.36.0" / "-".join(rows))
                for path in (run, run / "logs", run / "evidence", run / "project"):
                    self.assertEqual(path.stat().st_mode & 0o777, 0o700)
                self.assertEqual(list((run / "evidence").iterdir()), [])
                index = json.loads((run / "workspace.json").read_text())
                self.assertEqual(index["rows"], rows)
                self.assertEqual(index["commit"], git(self.source, "rev-parse", "HEAD"))
                self.assertEqual(index["commit"], git(run / "candidate", "rev-parse", "HEAD"))
                self.assertEqual((run / "project").resolve(), run / index["project"])
                data = (run / "manifest.json").read_bytes()
                self.assertEqual(data, (self.source / self.manifest).read_bytes())
                self.assertEqual(index["manifest_sha256"], hashlib.sha256(data).hexdigest())
                for real, visible in ((run / index["project"] / "lvx-state.yaml", run / "project/lvx-state.yaml"),
                                      (run / "evidence" / report, run / report)):
                    for revision in ("before", "after"):
                        tmp = real.with_suffix(".tmp")
                        tmp.write_text(revision)
                        tmp.replace(real)
                        self.assertEqual(visible.read_text(), revision)
                retry = prepare(self.source, mode, "0.36.0", rows)
                self.assertNotEqual(run, retry)
                self.assertEqual((run / report).read_text(), "after")
                self.assertFalse((retry / report).exists())

    def test_rejects_unsafe_destinations_and_invalid_selections(self):
        root = self.root / "qualification-evidence"
        for mode, rows in (("campaign", ["regression"]), ("isolated", ["unknown"]),
                           ("campaign", ["../bad"]), ("campaign", ["compact", "compact"]),
                           ("isolated", ["compact", "general-g6"])):
            with self.assertRaises(ValueError):
                prepare(self.source, mode, "0.36.0", rows)
        self.assertFalse(root.exists())
        root.symlink_to(self.source)
        with self.assertRaises(ValueError):
            prepare(self.source, "isolated", "0.36.0", ["regression"])
        root.unlink()
        root.mkdir()
        root.chmod(0o755)
        with self.assertRaises(ValueError):
            prepare(self.source, "isolated", "0.36.0", ["regression"])
        root.chmod(0o700)
        (self.source / "untracked").touch()
        with self.assertRaises(ValueError):
            prepare(self.source, "isolated", "0.36.0", ["regression"])
        self.assertEqual(list(root.iterdir()), [])
