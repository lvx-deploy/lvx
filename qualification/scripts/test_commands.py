"""No network. Exercise the user-facing path and exact private approvals."""

from contextlib import redirect_stdout, redirect_stderr
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from qualification.scripts import commands, live
from qualification.scripts.freeze import freeze, BINARIES
from qualification.scripts.inventory import archive, verify_residual_tags
from qualification.scripts.lifecycle import atomic
from qualification.scripts.qualification_queue import read_private, required_steps
from qualification.scripts.qualification_workspace import git

ROWS = ["gemma", "large", "llama"]


class Fake(live.Operations):
    calls = []
    fault = ""

    def aws(self, *args):
        self.calls.append(args[0])
        if args[0] == "sts":
            return dict(Account="0"*12 if self.fault == "identity" else "1"*12, Arn="synthetic")
        if args[0] == "pricing":
            return dict(PriceList=[json.dumps(dict(terms=dict(OnDemand=dict(a=dict(
                priceDimensions=dict(hour=dict(unit="Hrs", pricePerUnit=dict(USD="1"))))))))])
        if args[:2] == ("ec2", "describe-instances") and "Reservations[].Instances[].InstanceType" in args:
            return []
        if args[0] == "service-quotas":
            return dict(Quota=dict(Value=0 if self.fault == "quota" else 32))
        if self.fault in ("stale", "running", "unavailable", "extra"):
            if args[0] == "resourcegroupstaggingapi":
                return ["arn:aws:ec2:us-east-1:111111111111:instance/i-12345678"]
            if "Name=instance-id,Values=i-12345678" in args:
                if self.fault == "unavailable":
                    raise RuntimeError("access denied")
                state = "running" if self.fault == "running" else "terminated"
                return [{"id": "i-12345678", "state": state}]
            if self.fault == "extra" and args[1] == "describe-volumes":
                return ["vol-12345678"]
        return ["conflict"] if self.fault == "inventory" else []

    def cli(self, *args, **kwargs):
        self.calls.append(" ".join(args[:2]))
        if args[:2] == ("project", "init"):
            (self.project / "lvx-plan.yaml").write_text("id: prj-test\nnetwork:\n    zone_count: 4\n")
        if args[:2] == ("project", "bootstrap") and self.fault == "bootstrap":
            raise RuntimeError("fixture")
        return "No orphaned resources found\nNo candidates found by the checks performed"

    def test(self, phase, extra=None):
        self.calls.append(phase)
        if phase != "campaign":
            return
        self.assert_scope()
        root = self.run / "evidence"
        manifest = read_private(self.run / "manifest.json")
        ident = read_private(self.run / "identity.json")
        hashes = ident["binaries"]
        campaign = dict(Setup="PASS", Builds="PASS", Teardown="PASS", Rows=[], Commit=ident["candidate"],
                        RunnerCommit=ident["runner"], RunnerHash=hashes["workload.test"], CLIHash=hashes["lvx"],
                        SidecarHash=hashes["lvx-auth-linux-amd64"], ManifestSHA256=ident["manifest"])
        for name in self.scope["rows"]:
            spec = next(r for r in manifest["rows"] if r["id"] == name)
            (root / name).mkdir(mode=0o700)
            campaign["Rows"].append(dict(ID=name, Status="PASS"))
            atomic(root / name / "results.json", dict(schema_version=1, source_commit=ident["candidate"],
                cli_sha256=campaign["CLIHash"], sidecar_sha256=campaign["SidecarHash"], inference_recovery=False,
                shared_project=True, campaign_id=manifest["campaign_id"], runtime_digest=manifest["runtime_digest"],
                runtime_version=manifest["runtime_version"], manifest_sha256=ident["manifest"], model=spec["model"],
                model_revision=spec["revision"], row=name, results=[dict(ID=k, Status="PASS") for k in required_steps(spec, True)]))
        if self.fault == "service":
            campaign["Rows"][0]["Status"] = "FAIL"
        if self.fault == "audit":
            campaign["Teardown"] = "FAIL"
            path = root / "progress.jsonl"
            path.write_text(json.dumps(dict(time=live.now(), status="FAIL", step="pre-deletion audit")) + "\n")
        atomic(root / "campaign.json", campaign)
        if self.fault in ("service", "audit"):
            raise RuntimeError("failed assertion")

    def assert_scope(self):
        if self.scope["rows"] != ROWS or self.env["LVX_E2E_AWS_BUILD_CONCURRENCY"] != "1":
            raise AssertionError("unexpected admission")


class CommandTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name).resolve()
        self.source = root / "lvx"
        data = (commands.SOURCE / "qualification/campaigns/vllm-0.36.0.json").read_bytes()
        folder = self.source / "qualification/campaigns"
        folder.mkdir(parents=True)
        (folder / "vllm-0.36.0.json").write_bytes(data)
        git(self.source, "init", "-q")
        git(self.source, "add", ".")
        git(self.source, "-c", "user.email=example@example.org", "-c", "user.name=Test",
            "commit", "--quiet", "--no-gpg-sign", "-m", "fixture")
        self.root = root / "qualification-evidence"
        Fake.calls, Fake.fault = [], ""
        old = os.umask(0o077)
        self.addCleanup(os.umask, old)
        def build(run):
            for name in BINARIES:
                (run / name).write_text(name)
            (run / "runner/test/e2e").mkdir(parents=True)
            path = run / "workload.test"
            path.write_text("#!/bin/sh\necho '--- PASS: TestWorkloadImageMatchesCampaignExpectations (0.00s)'\n")
            path.chmod(0o700)
        execute = live.execute
        for p in (patch.object(commands, "SOURCE", self.source), patch.object(commands, "ROOT", self.root),
                  patch.object(commands, "freeze", lambda r, s: freeze(r, s, build)),
                  patch.object(live, "execute", lambda *args: execute(*args, factory=Fake)),
                  patch.object(live, "model_access"), patch.object(live, "locator", return_value={
                      "aws_profile": "fixture", "region": "us-east-1", "dockerhub": {"username": "fixture"}}),
                  patch.dict(live.HELPERS, child_environment=lambda *a: {}),
                  patch.dict(os.environ, {"LVX_QUALIFICATION_ACCOUNT": "1"*12, "LVX_E2E_AWS": "1"})):
            p.start()
            self.addCleanup(p.stop)
        self.call(["prepare", "0.36.0", "--rows", ",".join(ROWS)])
        self.run_dir = next(self.root.glob("*/*/*"))
        self.args = ["run", "0.36.0", "--attempt", self.run_dir.name, "--region", "us-east-1", "--zones", "4",
                     "--retention", "none", "--uncapped", "--hourly-cents", "800", "--reserve-cents", "2000",
                     "--fixed-cents", "2000", "--cleanup-minutes", "120"]

    def call(self, args, code=0):
        out = io.StringIO()
        with redirect_stdout(out), redirect_stderr(out):
            actual = commands.main(args)
        self.assertEqual(actual or 0, code, out.getvalue())
        return out.getvalue()

    def test_complete(self):
        token = self.call(self.args).split()[-1]
        self.call(self.args + ["--approve", "wrong"], 1)
        self.call(self.args + ["--approve", token, "--region", "us-east-2"], 1)
        self.assertEqual(Fake.calls, [])
        self.call(self.args + ["--approve", token])
        self.assertEqual(Fake.calls.count("campaign"), 1)
        self.assertEqual(len(list(self.run_dir.glob("*.zip"))), 1)
        def queue():
            return commands.review((self.run_dir / "manifest.json").read_bytes(), self.run_dir.parent.parent)
        self.assertEqual(set(queue()["passed"]), set(ROWS))
        next(self.run_dir.glob("*.zip")).write_bytes(b"corrupt")
        self.assertFalse(queue()["passed"])
        self.assertIn("Independent inventory clean", self.call(["status", "--attempt", self.run_dir.name]))
        self.call(self.args + ["--approve", token], 1)
        self.assertEqual(Fake.calls.count("campaign"), 1)

    def test_quota(self):
        Fake.fault = "quota"
        self.call(self.args + ["--approve", self.call(self.args).split()[-1]], 1)
        self.assertNotIn("project init", Fake.calls)

    def test_identity(self):
        Fake.fault = "identity"
        self.call(self.args + ["--approve", self.call(self.args).split()[-1]], 1)
        self.assertNotIn("project init", Fake.calls)

    def test_audit(self):
        Fake.fault = "audit"
        self.call(self.args + ["--approve", self.call(self.args).split()[-1]], 1)
        self.assertIn("Independent inventory clean", self.call(["status", "--attempt", self.run_dir.name]))
        self.assertEqual(read_private(self.run_dir / "evidence/campaign.json")["Teardown"], "FAIL")
        self.assertIn("Pre-deletion audit failed", self.call(["status", "--attempt", self.run_dir.name]))

    def test_service(self):
        Fake.fault = "service"
        self.call(self.args + ["--approve", self.call(self.args).split()[-1]], 1)
        self.assertIn("project audit", Fake.calls)
        self.assertEqual(read_private(self.run_dir / "evidence/campaign.json")["Rows"][0]["Status"], "FAIL")

    def test_bootstrap_failure_cleans_only_bound_project(self):
        Fake.fault = "bootstrap"
        self.call(self.args + ["--approve", self.call(self.args).split()[-1]], 1)
        self.assertIn("project delete", Fake.calls)
        self.assertIn("project audit", Fake.calls)
        self.assertNotIn("campaign", Fake.calls)

    def test_inventory(self):
        Fake.fault = "inventory"
        self.call(self.args + ["--approve", self.call(self.args).split()[-1]], 1)
        self.assertNotIn("Independent inventory clean", self.call(["status", "--attempt", self.run_dir.name]))
        self.assertFalse(commands.review((self.run_dir / "manifest.json").read_bytes(),
                                         self.run_dir.parent.parent)["passed"])

    def test_stale_tags_keep_original_count_and_archive_service_check(self):
        Fake.fault = "stale"
        self.call(self.args + ["--approve", self.call(self.args).split()[-1]])
        inv = read_private(self.run_dir / "verified.json")["invocation"]
        files = read_private(self.run_dir / f"evidence-{inv}.json")["files"]
        self.assertEqual(read_private(self.run_dir / f"inventory-{inv}.json")["tags"], 1)
        details = f"inventory-{inv}-tags.json"
        self.assertIn(details, files)
        self.assertEqual(read_private(self.run_dir / details)["instance-terminated"], 1)

    def test_tagged_instance_still_running(self):
        self.reject_inventory("running")

    def test_cannot_recheck_tag(self):
        self.reject_inventory("unavailable")

    def test_stale_tags_cannot_override_live_volume(self):
        self.reject_inventory("extra")

    def reject_inventory(self, fault):
        Fake.fault = fault
        self.call(self.args + ["--approve", self.call(self.args).split()[-1]], 1)
        self.assertFalse((self.run_dir / "verified.json").exists())

    def test_unsafe_archive(self):
        (self.run_dir / "evidence/log").symlink_to(self.run_dir / "manifest.json")
        with self.assertRaises(ValueError):
            archive(self.run_dir, "test", [])


class ResidualTagTests(unittest.TestCase):
    prefix = "arn:aws:ec2:us-east-1:111111111111:"

    def check(self, arns, aws):
        return verify_residual_tags(aws, arns, "111111111111", "us-east-1")

    def test_exact_service_queries(self):
        def aws(service, operation, *args):
            self.assertEqual(service, "ec2")
            if operation == "describe-nat-gateways":
                self.assertIn("--filter", args)
                self.assertIn("Name=nat-gateway-id,Values=nat-123456789abcdef01", args)
                return [{"id": "nat-123456789abcdef01", "state": "deleted"}]
            self.assertEqual(operation, "describe-snapshots")
            self.assertIn("Name=snapshot-id,Values=snap-abcdef12", args)
            self.assertIn("--owner-ids", args)
            return []
        self.assertEqual(self.check([self.prefix + "natgateway/nat-123456789abcdef01",
                                     self.prefix + "snapshot/snap-abcdef12"], aws),
                         {"natgateway-deleted": 1, "natgateway-absent": 0, "snapshot-absent": 1})

    def test_reject_unverified_arns(self):
        good = self.prefix + "instance/i-12345678"
        for arn in (good.replace("us-east-1", "us-east-2"), good.replace("111", "222"),
                    good + "?", self.prefix + "volume/vol-12345678", None):
            with self.subTest(arn=arn), self.assertRaises(ValueError):
                self.check([arn], lambda *a: self.fail("unexpected query"))

    def test_reject_existing_or_uncertain_service_results(self):
        for kind, response in (("snapshot/snap-12345678", [{"id": "snap-12345678", "state": "completed"}]),
                               ("natgateway/nat-12345678", [{"id": "nat-12345678", "state": "deleting"}]),
                               ("instance/i-12345678", [{"id": "i-87654321", "state": "terminated"}]),
                               ("instance/i-12345678", None)):
            with self.subTest(kind=kind), self.assertRaises(ValueError):
                self.check([self.prefix + kind], lambda *a: response)
