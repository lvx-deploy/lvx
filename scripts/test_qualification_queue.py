import hashlib
import json
from pathlib import Path
import tempfile
import unittest

import qualification_queue as queue


class QueueTests(unittest.TestCase):
    def test_compute(self):
        steps = [{"ID": name, "ElapsedMS": 900000} for name in
                 ("service-and-resume", "regional-workload-measurement", "two-instance-overlap")]
        campaign = {"Phases": [dict(Name="image build and resume", Rows=["row"], Status="PASS", ElapsedMS=3600000)]}
        usage = queue.compute_usage(dict(id="row", instance_type="g6.2xlarge"), dict(results=steps), campaign)
        with self.assertRaises(ValueError):
            queue.estimate_compute({"row": usage}, {"g6.2xlarge": 100})
        self.assertEqual(queue.estimate_compute({"row": usage}, {"g6.2xlarge": 100, "c6i.large": 20}), 205)

    def test_december_queue(self):
        source = Path(__file__).resolve().parents[1]
        data = (source / "test/e2e/testdata/qualification/campaigns/vllm-0.36.0.json").read_bytes()
        digest = hashlib.sha256(data).hexdigest()
        self.assertEqual(digest, "0062245b117ec4e292696a5c35b6e694ba893ea1ce895ea300b8f2f9a94b4d11")
        manifest = json.loads(data)
        passed = {"compact", "general-g5", "general-g6", "mistral", "regression"}
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for row in manifest["rows"]:
                name = row["id"]
                if name not in passed:
                    continue
                shared = name != "regression"
                evidence = root / name / "attempt/evidence"
                folder = evidence / name if shared else evidence
                folder.mkdir(parents=True)
                record = dict(schema_version=1, source_commit="a"*40, cli_sha256="b"*64, sidecar_sha256="c"*64,
                              inference_recovery=False, shared_project=shared, campaign_id=manifest["campaign_id"],
                              runtime_digest=manifest["runtime_digest"], runtime_version=manifest["runtime_version"],
                              manifest_sha256=digest, model=row["model"], model_revision=row["revision"], row=name,
                              results=[dict(ID=k, Status="PASS") for k in queue.required_steps(row, shared)])
                files = {folder / "results.json": record}
                if shared:
                    files[evidence / "campaign.json"] = dict(Setup="PASS", Teardown="PASS", ManifestSHA256=digest,
                        CLIHash="b"*64, SidecarHash="c"*64, Commit="a"*40, Rows=[dict(ID=name, Status="PASS")])
                for path, value in files.items():
                    path.write_text(json.dumps(value))
                    path.chmod(0o600)
            report = queue.review(data, root)
            self.assertEqual(set(report["passed"]), passed)
            self.assertEqual(report["isolated"], [])
            self.assertEqual(report["campaign"], ["large", "gemma", "llama"])

    def test_review(self):
        source = Path(__file__).resolve().parents[1]
        data = (source / "test/e2e/testdata/qualification/campaigns/vllm-0.36.0.json").read_bytes()
        manifest = json.loads(data)
        row = next(r for r in manifest["rows"] if r["id"] == "compact")
        digest = hashlib.sha256(data).hexdigest()
        record = dict(schema_version=1, source_commit="a"*40, cli_sha256="b"*64, sidecar_sha256="c"*64,
                      inference_recovery=False, shared_project=True, campaign_id=manifest["campaign_id"],
                      runtime_digest=manifest["runtime_digest"], runtime_version=manifest["runtime_version"],
                      manifest_sha256=digest, model=row["model"], model_revision=row["revision"], row="compact",
                      results=[dict(ID=name, Status="PASS") for name in queue.required_steps(row, True)])
        campaign = dict(Setup="PASS", Teardown="PASS", ManifestSHA256=digest, CLIHash="b"*64,
                        SidecarHash="c"*64, Commit="a"*40, Rows=[dict(ID="compact", Status="PASS"),
                                                              dict(ID="mistral", Status="BLOCKED")])
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            directory = root / "compact-mistral/run/evidence"
            folder = directory / "continuation-test/compact"
            folder.mkdir(parents=True)
            result = folder / "results.json"
            path = directory / "campaign.json"

            def save(p, d):
                p.write_text(json.dumps(d))
                p.chmod(0o600)

            save(result, record)
            save(path, campaign)
            report = queue.review(data, root)
            self.assertEqual(report["passed"], {"compact": "a"*40})
            self.assertEqual(report["isolated"], ["regression"])
            self.assertIn("mistral", report["campaign"])
            self.assertNotIn("compact", report["campaign"])
            self.assertIn("compact", queue.review(data, root, ["compact"])["campaign"])
            for change in (dict(Teardown="FAIL"), dict(Commit="f"*40), dict(ManifestSHA256="e"*64)):
                save(path, dict(campaign, **change))
                self.assertFalse(queue.review(data, root)["passed"])
            save(path, campaign)
            for change in (dict(inference_recovery=True), dict(model_revision="0"*40),
                           dict(results=record["results"][:-1]), dict(results=[])):
                save(result, dict(record, **change))
                self.assertFalse(queue.review(data, root)["passed"])
            result.chmod(0o644)
            with self.assertRaises(ValueError):
                queue.review(data, root)
