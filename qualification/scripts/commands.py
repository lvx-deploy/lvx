"""Prepare, observe and explicitly authorize private shared campaigns."""

import argparse
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys

from qualification.monitor import qualification_monitor as monitor
from . import qualification_window as window
from .freeze import freeze, verify, sha
from .lifecycle import Attempt, atomic
from .qualification_queue import read_private, review
from .qualification_workspace import frozen_manifest, git, prepare

SOURCE = Path(__file__).resolve().parents[2]
ROOT = SOURCE.parent / "qualification-evidence"
if SOURCE.name == "runner" and SOURCE.parents[3].name == "qualification-evidence":
    ROOT = SOURCE.parents[3]
    monitor.ROOT = ROOT
LIVE = ("run", "resume", "recover", "cleanup")


def find(attempt):
    if not re.fullmatch(r"[A-Za-z0-9_-]{1,100}", attempt):
        raise ValueError("Use an exact attempt ID")
    choices = list(ROOT.glob("vllm-*/*/" + attempt))
    if len(choices) != 1:
        raise ValueError("Expected one matching attempt")
    run = choices[0]
    for directory in (ROOT, run.parent.parent, run.parent, run):
        monitor.private_dir(directory)
    return run


def prepare_command(args):
    if not re.fullmatch(r"\d+\.\d+\.\d+", args.version):
        raise ValueError("Use a numeric runtime version")
    runtime = "vllm-" + args.version
    rev = git(SOURCE, "rev-parse", "--verify", "--end-of-options", args.candidate + "^{commit}")
    _, data = frozen_manifest(SOURCE, rev, runtime)
    queue = review(data, ROOT / runtime)
    print("Earlier passes to review", ", ".join(queue["passed"]) or "none")
    print("Isolated scenarios", ", ".join(queue["isolated"]) or "none")
    print("Review cleanup exceptions", ", ".join(queue["review_cleanup"]) or "none")
    rows = args.rows.split(",") if args.rows else list(queue["campaign"])
    if not args.rows and "gemma" in rows:
        rows.insert(0, rows.pop(rows.index("gemma")))
    with ExitStack() as stack:
        def allocated(path):
            nonlocal attempt
            attempt = stack.enter_context(Attempt(path, "prepare"))
            print("Attempt", path.name, flush=True)
            print("Workspace", path, flush=True)
            attempt.event("source freeze", "RUNNING")
        attempt = None
        run = prepare(SOURCE, "campaign", args.version, rows, rev, allocated)
        attempt.event("source freeze", "PASS")
        with attempt.phase("freeze runner and compile"):
            identity = freeze(run, SOURCE)
        with attempt.phase("offline compatibility"):
            env = {k: v for k, v in os.environ.items() if not k.startswith(("LVX_", "AWS_", "DOCKER_", "HUGGING_"))}
            result = subprocess.run([run / "workload.test", "-test.v", "-test.count=1",
                "-test.run=^TestWorkloadImageMatchesCampaignExpectations$"], cwd=run / "runner/test/e2e",
                env=env, check=True, stdout=subprocess.PIPE, timeout=240)
            if b"--- PASS: TestWorkloadImageMatchesCampaignExpectations " not in result.stdout:
                raise ValueError("Compatibility test did not run")
        attempt.state["next"] = "preview run"
    print("Ordered rows", ",".join(rows), "with one build worker")
    print(json.dumps(identity, indent=2))
    print("Missing approval for AWS scope, public exposure, spending, cleanup and retention.")


def control(args):
    choices = []
    if not re.fullmatch("[a-f0-9]{32}", args.run_id):
        raise ValueError("Use an exact work-window ID")
    for path in ROOT.glob("vllm-*/*/*/evidence"):
        try:
            run = find(path.parent.name)
            invocation = monitor.invocation(run)
            record = window.read_record(invocation)
            if record["RunID"] == args.run_id and record["Active"]:
                choices.append(invocation)
        except monitor.ERRORS:
            continue
    if len(choices) != 1:
        raise ValueError("Expected one active work window with that ID")
    call = [args.action, str(choices[0]), "--run-id", args.run_id]
    for key in ("until", "usd", "approve", "approve_idle_charges"):
        value = getattr(args, key, None)
        if value:
            call.append("--" + key.replace("_", "-"))
            if value is not True:
                call.append(str(value))
    return window.main(call)


def scope(args, run):
    identity = verify(run)
    if git(SOURCE, "rev-parse", "HEAD") != identity["runner"] or git(SOURCE, "status", "--porcelain"):
        raise ValueError("Use the clean frozen runner checkout")
    record = read_private(run / "workspace.json")
    manifest = read_private(run / "manifest.json")
    version = manifest["runtime_version"].lstrip("v")
    if args.action == "run" and version != args.version:
        raise ValueError("Version does not match this attempt")
    selected = {row["id"]: row for row in manifest["rows"] if row["id"] in record["rows"]}
    account = os.getenv("LVX_QUALIFICATION_ACCOUNT", "")
    if not re.fullmatch(r"\d{12}", account) or not re.fullmatch("[a-z]{2}-[a-z]+-[1-9]", args.region):
        raise ValueError("Set LVX_QUALIFICATION_ACCOUNT and specify the approved AWS region")
    if args.action == "cleanup" and args.retention != "none":
        raise ValueError("Cleanup cannot retain resources")
    from .live import locator
    profile = locator()["aws_profile"]
    approval = dict(attempt=run.name, identity=sha(run / "identity.json"), action=args.action,
                    account=account, profile=profile, region=args.region, zones=args.zones, rows=record["rows"],
                    workers=1, gpu=max(r["max_gpu_instances"] for r in selected.values()),
                    vcpu=max(r["max_gvt_vcpus"] for r in selected.values()), generator="c6i.large",
                    public_http=True, synthetic=True, retention=args.retention, ceiling=args.ceiling,
                    minutes=args.minutes, reserve=args.reserve_cents, cleanup=args.cleanup_minutes,
                    hourly=args.hourly_cents, fixed=args.fixed_cents, version=version)
    if any(type(n) is not int or n <= 0 for n in (args.reserve_cents, args.hourly_cents, args.fixed_cents,
           args.cleanup_minutes, args.minutes if args.minutes is not None else 1,
           args.ceiling if args.ceiling is not None else 1)):
        raise ValueError("Invalid spending or time choice")
    binding = run / "binding.json"
    campaign = run / "evidence/campaign.json"
    monitor.private_dir(run / "evidence")
    if args.action == "run":
        if binding.exists() or any((run / "evidence").iterdir()) or any((run / "project").iterdir()):
            raise ValueError("Attempt already started")
    else:
        saved = read_private(binding)
        if any(saved[k] != approval[k] for k in ("account", "profile", "region", "zones", "identity", "attempt")):
            raise ValueError("Project scope changed")
        approval["project"] = saved["project"]
        prior = read_private(campaign) if campaign.exists() else {}
        approval["checkpoint"] = sha(campaign) if prior else None
        if args.action != "cleanup":
            key = "Pause" if args.action == "resume" else "Savepoint"
            if (not prior.get(key) or prior.get("Teardown") != "NOT RUN"
                    or (prior[key].get("Change") or {}).get("Phase") in ("inventory pending", "cascade requested")):
                raise ValueError("No matching checkpoint or teardown already started")
    if not (0 < args.cleanup_minutes <= 720 and (args.minutes is None or args.minutes <= 1440)):
        raise ValueError("Invalid work or cleanup duration")
    approval["prior"] = sha(run / "status.json")
    return approval


def authorize(args, run):
    from .live import execute
    proposal = scope(args, run)
    digest = hashlib.sha256(json.dumps(proposal, sort_keys=True).encode()).hexdigest()
    if not args.approve:
        print(json.dumps({k: v for k, v in proposal.items() if k not in ("account", "profile", "project")}, indent=2))
        print("Private account and profile bound. No AWS calls. After explicit approval repeat with --approve", digest)
        return 0
    if args.approve != digest or os.environ.get("LVX_E2E_AWS") != "1":
        raise ValueError("Matching approval and LVX_E2E_AWS=1 required")
    with Attempt(run, args.action, proposal["prior"]) as attempt:
        atomic(run / ("approval-" + attempt.state["invocation"] + ".json"), proposal)
        return execute(run, attempt, proposal)


def parser():
    p = argparse.ArgumentParser(description=__doc__)
    sub = p.add_subparsers(dest="action", required=True)
    cmd = sub.add_parser("prepare", help="freeze a local shared campaign without AWS")
    cmd.add_argument("version")
    cmd.add_argument("--candidate", default="HEAD")
    cmd.add_argument("--rows", help="ordered comma-separated shared rows")
    for action in ("watch", "status"):
        cmd = sub.add_parser(action)
        target = cmd.add_mutually_exclusive_group(required=action == "status")
        target.add_argument("--attempt")
        if action == "watch":
            target.add_argument("--latest", action="store_true")
            cmd.add_argument("--once", action="store_true")
        cmd.add_argument("--events", action="store_true")
    for action in ("pause", "abort", "extend", "raise"):
        cmd = sub.add_parser(action)
        cmd.add_argument("--run-id", required=True)
        if action == "pause":
            cmd.add_argument("--approve-idle-charges", required=True, action="store_true")
        if action in ("extend", "raise"):
            cmd.add_argument("--approve", action="store_true")
            cmd.add_argument("--until" if action == "extend" else "--usd", required=True)
    for action in LIVE:
        cmd = sub.add_parser(action, help="preview first, use matching --approve for live work")
        if action == "run":
            cmd.add_argument("version")
        cmd.add_argument("--attempt", required=True)
        cmd.add_argument("--region", required=True)
        cmd.add_argument("--zones", type=int, choices=(3, 4), required=True)
        cmd.add_argument("--retention", choices=("none", "idle", "active"), required=True)
        budget = cmd.add_mutually_exclusive_group(required=True)
        budget.add_argument("--ceiling", type=int)
        budget.add_argument("--uncapped", action="store_true")
        cmd.add_argument("--minutes", type=int)
        for option in ("hourly-cents", "fixed-cents", "reserve-cents", "cleanup-minutes"):
            cmd.add_argument("--" + option, type=int, required=True)
        cmd.add_argument("--approve", metavar="PREVIEW_HASH")
    return p


def main(argv=None):
    os.umask(0o077)
    args = parser().parse_args(argv)
    try:
        if args.action == "prepare":
            return prepare_command(args)
        if args.action in ("watch", "status"):
            call = [str(find(args.attempt))] if args.attempt else []
            if getattr(args, "latest", False):
                call.append("--latest")
            if args.action == "status" or args.once:
                call.append("--once")
            if args.events:
                call.append("--events")
            return monitor.main(call)
        if args.action in LIVE:
            return authorize(args, find(args.attempt))
        return control(args)
    except (OSError, ValueError, LookupError, TypeError, subprocess.SubprocessError, RuntimeError) as error:
        print(str(error) if type(error) is ValueError else "Cannot verify qualification step. Check private status.",
              file=sys.stderr)
        return 1
