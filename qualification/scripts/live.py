"""Supervise the approved private campaign. Use the frozen CLI for every mutation."""

from datetime import datetime, timedelta, timezone
from decimal import Decimal
import json
import os
from pathlib import Path
import re
import signal
import urllib.error
import runpy
import subprocess
import urllib.request

from .freeze import verify, sha
from .inventory import inventory, archive, verify_results
from .lifecycle import atomic, now
from .qualification_queue import read_private
from .qualification_window import check

HELPERS = runpy.run_path(str(Path(__file__).with_name("qualification-env.py")))
PREFIX = "LVX_E2E_AWS_"


def locator():
    path = Path.home() / ".config/lvx-deploy/qualification.json"
    read_private(path)
    if path.parent.is_symlink() or path.parent.stat().st_mode & 0o077:
        raise ValueError("Check private credential locator permissions")
    try:
        return HELPERS["load_config"](path)
    except HELPERS["ConfigurationError"]:
        raise ValueError("Check qualification credential locator") from None


def settings(run, scope, manifest, started):
    s = scope
    values = dict(PROJECT_DIR=str((run / "project").resolve()), EXPECT_REGION=s["region"],
                  EXPECT_ACCOUNT_ID=s["account"], EXPECT_PROFILE=s["profile"], WORKLOAD_ROWS=",".join(s["rows"]),
                  WORKLOAD_RUNTIME_DIGEST=manifest["runtime_digest"], WORKLOAD_EVIDENCE_DIR=str(run / "evidence"),
                  MAX_GPU_INSTANCES=s["gpu"], MAX_GVT_VCPUS=s["vcpu"], REQUIRE_DOCKER_HUB_TOKEN=1,
                  BUILD_CONCURRENCY=1, WORKLOAD_MANIFEST="vllm-" + s["version"] + ".json",
                  WORKLOAD_HOURLY_CENTS=s["hourly"], WORKLOAD_FIXED_CENTS=s["fixed"],
                  WORKLOAD_RESERVE_CENTS=s["reserve"], WORKLOAD_CLEANUP_MINUTES=s["cleanup"],
                  WORKLOAD_STARTED_UTC=started.strftime("%Y-%m-%dT%H:%M:%SZ"))
    if any(row["gated"] for row in manifest["rows"] if row["id"] in s["rows"]):
        values["REQUIRE_HUGGING_FACE_TOKEN"] = 1
    if s["action"] != "run":
        values["CAMPAIGN_ACTION"] = s["action"]
    if s["ceiling"] is None:
        values["WORKLOAD_UNCAPPED"] = 1
    else:
        values["WORKLOAD_CEILING_USD"] = s["ceiling"]
    if s["minutes"]:
        values["WORKLOAD_APPROVED_MINUTES"] = s["minutes"]
        values["WORKLOAD_DEADLINE_UTC"] = (started + timedelta(minutes=s["minutes"])).strftime("%Y-%m-%dT%H:%M:%SZ")
    if s["retention"] != "none":
        values.update(CAMPAIGN_RETAIN="on-audit-or-sso", CAMPAIGN_PAUSE_ON_CAPACITY=1)
    if s["retention"] == "active":
        values.update(CAMPAIGN_DEFER_VERIFICATION=1, CAMPAIGN_HOLD_ACTIVE=1)
    return {PREFIX + k: str(v) for k, v in values.items()}


def price(aws, region, name):
    terms = dict(instanceType=name, operatingSystem="Linux", preInstalledSw="NA",
                 tenancy="Shared", capacitystatus="Used", regionCode=region)
    data = aws("pricing", "get-products", "--service-code", "AmazonEC2", "--filters",
               *(f"Type=TERM_MATCH,Field={k},Value={v}" for k, v in terms.items()))
    rates = {Decimal(d["pricePerUnit"]["USD"]) for item in data["PriceList"]
             for term in json.loads(item)["terms"]["OnDemand"].values()
             for d in term["priceDimensions"].values() if d["unit"] == "Hrs"}
    if len(rates) != 1 or not 0 < next(iter(rates)) < 10000:
        raise ValueError("Ambiguous or missing on-demand price")
    return rates.pop()


def model_access(rows, token):
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *args):
            return None
    for row in rows:
        headers = {"Authorization": "Bearer " + token} if row["gated"] else {}
        # The authenticated tree API checks the exact revision without
        # forwarding the token to a signed download redirect.
        url = "https://huggingface.co/api/models/" + row["model"] + "/tree/" + row["revision"]
        req = urllib.request.Request(url, headers=headers)
        with urllib.request.build_opener(NoRedirect).open(req, timeout=30) as stream:
            paths = [entry["path"] for entry in json.load(stream)]
            weights = [key for key in paths if re.fullmatch(r"[A-Za-z0-9._-]+\.safetensors", key)]
            if "config.json" not in paths or not weights:
                raise ValueError("Pinned model revision or weights not accessible")
        url = "https://huggingface.co/" + row["model"] + "/resolve/" + row["revision"] + "/" + weights[0]
        req = urllib.request.Request(url, method="HEAD", headers=headers)
        try:
            with urllib.request.build_opener(NoRedirect).open(req, timeout=30) as response:
                if response.status != 200 or response.headers.get("X-Repo-Commit") != row["revision"]:
                    raise ValueError("Gated model check failed")
        except urllib.error.HTTPError as exc:
            if exc.code not in (302, 307) or exc.headers.get("X-Repo-Commit") != row["revision"]:
                raise ValueError("Gated model access not confirmed") from None


class Operations:
    def __init__(self, run, scope, env):
        self.run, self.scope, self.env = run, scope, env
        self.project = (run / "project").resolve()
        self.tokens = {}

    def call(self, cmd, cwd, extra=None, timeout=300):
        result = subprocess.run(cmd, cwd=cwd, env={**self.env, **(extra or {})},
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                timeout=timeout, start_new_session=timeout is None)
        if result.returncode:
            raise RuntimeError("Private command failed")
        return result.stdout.decode(errors="replace")

    def cli(self, *args, tokens=False, timeout=300):
        return self.call([self.run / "lvx", *args], self.project, self.tokens if tokens else {}, timeout)

    def aws(self, *args):
        region = "us-east-1" if args[0] == "pricing" else self.scope["region"]
        return json.loads(self.call(["aws", *args, "--region", region, "--profile", self.scope["profile"],
                                    "--output", "json", "--no-cli-pager"], self.run, timeout=120))

    def test(self, phase, extra=None):
        probe = phase != "campaign"
        name = "TestQualificationProbeAWS" if probe else "TestWorkloadCampaignAWS"
        flags = {"LVX_E2E_AWS": "1", "LVX_QUALIFICATION_FROZEN": "1"}
        if probe:
            flags.update(LVX_QUALIFICATION_PROBE="1", LVX_QUALIFICATION_PHASE=phase,
                         LVX_QUALIFICATION_ZONES=str(self.scope["zones"]))
        else:
            flags.update(self.tokens, LVX_E2E_AWS_RUN_WORKLOAD_CAMPAIGN="1")
        output = self.call([self.run / "workload.test", "-test.run=^" + name + "$", "-test.v",
                           "-test.count=1", "-test.timeout=0"], self.run / "runner/test/e2e",
                           {**flags, **(extra or {})}, timeout=240 if probe else None)
        if not probe:
            self.log("campaign test exited")
        if "--- PASS: " + name + " " not in output or "--- SKIP:" in output:
            raise RuntimeError("Qualification did not execute")

    def log(self, step):
        # Keep only fixed supervisor messages. Detailed diagnostics belong
        # to the harness's private, redacted evidence files.
        fd = os.open(self.run / "logs/runner.log", os.O_WRONLY | os.O_APPEND | os.O_CREAT | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, "a") as stream:
            stream.write(now() + " " + step + "\n")

    def project_id(self):
        text = (self.project / "lvx-plan.yaml").read_text()
        ids = re.findall(r"(?m)^id:\s*(prj-[A-Za-z0-9]+)\s*$", text)
        if len(ids) != 1 or not re.search(r"(?m)^\s+zone_count:\s*" + str(self.scope["zones"]) + r"\s*$", text):
            raise ValueError("Cannot verify project and zone count")
        return ids[0]


def preflight(ops, attempt, rows, config):
    s = ops.scope
    with attempt.phase("CLI and SDK identity"):
        caller = ops.aws("sts", "get-caller-identity")
        if caller["Account"] != s["account"] or not caller["Arn"]:
            raise ValueError("Unexpected AWS account")
        ops.test("identity", {"LVX_QUALIFICATION_ARN": caller["Arn"]})
        attempt.state["access"] = now()
    if s["action"] == "cleanup":
        return
    with attempt.phase("pricing"):
        rates = {name: price(ops.aws, s["region"], name) for name in
                 {r["instance_type"] for r in rows} | {s["generator"]}}
        peak = max(rates[r["instance_type"]] * r["max_gpu_instances"] for r in rows) + rates[s["generator"]]
        if peak * 100 >= s["hourly"]:
            raise ValueError("Hourly allowance does not cover compute and noncompute costs")
        atomic(ops.run / "prices.json", {name: str(value) for name, value in rates.items()})
    with attempt.phase("quota and regional usage"):
        quota = ops.aws("service-quotas", "get-service-quota", "--service-code", "ec2",
                        "--quota-code", "L-DB2E81BA")["Quota"]["Value"]
        if quota < s["vcpu"]:
            raise ValueError("Insufficient applied G/VT quota")
        if s["action"] == "run":
            ops.test("usage")
            standard = ops.aws("service-quotas", "get-service-quota", "--service-code", "ec2",
                               "--quota-code", "L-1216C47A")["Quota"]["Value"]
            active = ops.aws("ec2", "describe-instances", "--filters",
                             "Name=instance-state-name,Values=pending,running", "--query",
                             "Reservations[].Instances[].InstanceType")
            # Count all non-G/VT instances conservatively against Standard.
            used = 0
            for typ in set(active):
                if not typ.startswith(("g", "vt")):
                    record = ops.aws("ec2", "describe-instance-types", "--instance-types", typ)
                    used += active.count(typ) * record["InstanceTypes"][0]["VCpuInfo"]["DefaultVCpus"]
            if standard < used + 2:
                raise ValueError("No verified Standard CPU headroom for the load generator")
    with attempt.phase("zone offerings"):
        ops.test("offerings")
    with attempt.phase("runtime digest"):
        ops.test("digest")
    with attempt.phase("credential and gated model access"):
        try:
            env = HELPERS["child_environment"](config, ops.env, True, any(r["gated"] for r in rows))
        except HELPERS["ConfigurationError"]:
            raise ValueError("Check credential references") from None
        ops.tokens = {key: env[key] for key in ("DOCKER_HUB_TOKEN", "HUGGING_FACE_TOKEN") if key in env}
        model_access(rows, ops.tokens.get("HUGGING_FACE_TOKEN"))


def finalize(ops, attempt, pid, identity, passed):
    run, s = ops.run, ops.scope
    invocation = attempt.state["invocation"]
    attempt.state.update(next="cleanup after review", controls="status", owner="maintainer")
    problems = []
    def check_absence():
        if ops.project_id() != pid or ops.aws("sts", "get-caller-identity")["Account"] != s["account"]:
            raise ValueError("Inventory scope changed")
        inventory(ops.aws, pid, run / ("inventory-" + invocation + ".json"),
                  account=s["account"], region=s["region"])
    def check_cli():
        audit = ops.cli("project", "audit")
        discovery = ops.cli("aws", "purge", "--dry-run", "--project-id", pid, "--account-id", s["account"],
                            "--region", s["region"], "--aws-profile", s["profile"])
        if "No orphaned resources found" not in audit or "No candidates found by the checks performed" not in discovery:
            raise ValueError("Post-deletion checks need review")
    for phase, work in (("direct inventory", check_absence), ("audit and read-only discovery", check_cli)):
        try:
            with attempt.phase(phase):
                work()
        except Exception:
            problems.append(phase)
    if not problems:
        attempt.event("independent inventory clean", "PASS", disposition="Independent inventory clean",
                      exposure="No continuing resources detected", owner="none", next="review evidence")
    with attempt.phase("privacy and archive readback"):
        archive(run, invocation, ops.tokens.values())
    if problems:
        raise ValueError("Independent cleanup verification incomplete")
    if passed and s["action"] != "cleanup":
        with attempt.phase("verify required results"):
            verify_results(run, identity, s["rows"])
            atomic(run / "verified.json", dict(campaign=sha(run / "evidence/campaign.json"),
                   identity=sha(run / "identity.json"), invocation=invocation,
                   archive=sha(run / ("evidence-" + invocation + ".zip"))))


def execute(run, attempt, scope, factory=Operations):
    s = scope
    if sha(run / "identity.json") != s["identity"]:
        raise ValueError("Changed frozen identities")
    identity = verify(run)
    manifest = read_private(run / "manifest.json")
    rows = [row for row in manifest["rows"] if row["id"] in s["rows"]]
    config = locator()
    if config["aws_profile"] != s["profile"]:
        raise ValueError("Operator profile changed")
    config["region"] = s["region"]
    env = {k: v for k, v in os.environ.items() if not k.startswith(("LVX_", "AWS_", "HUGGING_", "DOCKER_"))}
    env.update(AWS_PROFILE=s["profile"], AWS_REGION=s["region"], AWS_DEFAULT_REGION=s["region"], NO_COLOR="1")
    env.update(settings(run, s, manifest, datetime.now(timezone.utc)))
    env.update(LVX_E2E_AWS_CAMPAIGN_COMMIT=identity["candidate"], LVX_E2E_AWS_CAMPAIGN_MANIFEST_SHA256=identity["manifest"])
    check(env)
    ops = factory(run, s, env)
    fresh = s["action"] == "run"
    if not fresh:
        if ops.project_id() != s["project"]:
            raise ValueError("Project identity changed")
        path = run / "evidence/campaign.json"
        if (sha(path) if path.exists() else None) != s["checkpoint"]:
            raise ValueError("Preview the current checkpoint")
    preflight(ops, attempt, rows, config)
    binding = run / "binding.json"
    report = run / "evidence/campaign.json"
    if fresh:
        name = "qual-" + attempt.state["invocation"][:10]
        with attempt.phase("project initialization"):
            check(env)
            ops.cli("project", "init", "--name", name, "--aws-profile", s["profile"],
                    "--region", s["region"], "--zone-count", str(s["zones"]))
            pid = ops.project_id()
            atomic(binding, dict(s, project=pid, name=name))
    else:
        pid, name = s["project"], read_private(binding)["name"]
        if pid != ops.project_id():
            raise ValueError("Project identity changed")
    env.update(LVX_E2E_AWS_EXPECT_PROJECT_ID=pid, LVX_E2E_AWS_EXPECT_PROJECT_NAME=name)
    attempt.state.update(owner="maintainer", exposure="Resources may be billable. Public HTTP may be active.",
                         next="review state before cleanup")
    if fresh:
        try:
            bootstrap(ops, attempt, env, config, rows)
        except Exception:
            # The Go writer has never started. Limit rollback to the
            # just-created project and re-check ownership before deletion.
            cleanup_bootstrap(ops, attempt, pid)
            finalize(ops, attempt, pid, identity, False)
            raise
    return campaign(ops, attempt, pid, identity, fresh, report)


def cleanup_bootstrap(ops, attempt, pid):
    with attempt.phase("bootstrap cleanup"):
        if ops.project_id() != pid or ops.aws("sts", "get-caller-identity")["Account"] != ops.scope["account"]:
            raise ValueError("Bootstrap identity changed")
        ops.cli("project", "delete", "--cascade", "--yes")
        ops.cli("deploy", "--yes", "--keep-local-files", "--wait-services", timeout=ops.scope["cleanup"]*60)


def bootstrap(ops, attempt, env, config, rows):
    with attempt.phase("bootstrap"):
        check(env)
        ops.cli("project", "bootstrap", timeout=1200)
    with attempt.phase("credential setup"):
        check(env)
        ops.cli("credentials", "add", "dockerhub", "--username", config["dockerhub"]["username"], tokens=True)
        if any(row["gated"] for row in rows):
            ops.cli("credentials", "add", "huggingface", tokens=True)


def shell_identity(project):
    return [sha(project / name) if (project / name).exists() else None
            for name in ("lvx-plan.yaml", "lvx-state.yaml")]


def campaign(ops, attempt, pid, identity, fresh, report):
    s, run, env = ops.scope, ops.run, ops.env
    prior = read_private(report) if report.exists() else {}
    passed = False
    if s["action"] == "cleanup" and not (prior.get("Pause") or prior.get("Savepoint")):
        if not report.exists() and not (run / "handoff").exists():
            cleanup_bootstrap(ops, attempt, pid)
    else:
        if fresh:
            before = shell_identity(ops.project)
            (run / "handoff").touch(exist_ok=False, mode=0o600)
        try:
            with attempt.phase("campaign preflight and execution", owner="runner", controls="status | work-window controls"):
                check(env)
                # Terminal interrupts must not kill a detached deployment.
                # Use the work-window abort request to drive ordered cleanup.
                previous = signal.signal(signal.SIGINT, lambda *_: print("Use qualify abort with the active run ID.", flush=True))
                try:
                    ops.test("campaign")
                finally:
                    signal.signal(signal.SIGINT, previous)
                passed = True
        except RuntimeError:
            ops.log("campaign test failed or stopped")
            passed = False
    result = read_private(report) if report.exists() else {}
    if fresh and not report.exists() and not any((run / "evidence").iterdir()):
        # No handoff evidence permits automatic deletion only if the
        # project is still the exact shell seen before invoking the adapter.
        if before == shell_identity(ops.project):
            cleanup_bootstrap(ops, attempt, pid)
    if result.get("Pause") or result.get("Savepoint"):
        idle = bool(result.get("Pause"))
        point = result.get("Pause") or result["Savepoint"]
        if (point.get("Change") or {}).get("Phase") != "inventory pending":
            action = "resume" if idle else "recover"
            if result.get("Teardown") not in (None, "NOT RUN"):
                action = "cleanup"
            attempt.event("idle pause" if idle else "unverified checkpoint", "BLOCKED", owner="maintainer",
                          next=action + " or cleanup" if action != "cleanup" else action,
                          disposition="Ongoing charges possible. Fresh approval required.")
            raise ValueError("Campaign stopped at a retained checkpoint")
    finalize(ops, attempt, pid, identity, passed)
    if not passed and s["action"] != "cleanup":
        raise ValueError("Campaign failed. Review independent cleanup separately")
