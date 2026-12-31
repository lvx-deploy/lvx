#!/usr/bin/env python3
"""Reconstruct the qualification queue from local evidence without launching AWS work."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import stat


def required_steps(row, shared):
    steps = ["service-and-resume", "authenticated-api-and-streaming", "usage-and-privacy-schema",
             "initial-cuda-startup", "context-boundary", "initial-operational-privacy-and-execution-dtype",
             "settled-no-op"]
    if row["purpose"] == "representative-workload":
        if row["reasoning_probe"]:
            steps.append("reasoning-api")
        if row["media_probe"]:
            steps.append("text-only-media-rejection-and-no-fetch")
        steps.extend(["regional-workload-measurement", "two-instance-overlap"])
    if shared:
        return steps + ["row-cleanup-and-shared-project-verification"]
    steps = ["image-build-and-resume", "network-edge"] + steps
    steps.extend(["key-rate-limit-and-restoration", "key-rotation", "scale-to-zero-and-restore",
                  "replacement-operational-privacy-and-execution-dtype"])
    if row["purpose"] == "internal-regression":
        steps.append("model-worker-failure-and-retry")
    return steps + ["cascade-cleanup-and-absence"]


def complete(record, row, manifest, digest, campaign):
    shared = campaign is not None
    if (record.get("diagnostic", False) is not False or record.get("inference_recovery") is not False
            or record.get("shared_project", False) is not shared
            or record.get("schema_version") != 1 or record.get("manifest_sha256") != digest
            or record.get("campaign_id") != manifest["campaign_id"]
            or record.get("runtime_digest") != manifest["runtime_digest"]
            or record.get("runtime_version") != manifest["runtime_version"]
            or record.get("model") != row["model"] or record.get("model_revision") != row["revision"]
            or record.get("row") != row["id"] or not re.fullmatch("[0-9a-f]{40}", record.get("source_commit", ""))
            or any(not re.fullmatch("[0-9a-f]{64}", record.get(k, "")) for k in ("cli_sha256", "sidecar_sha256"))):
        return False
    if shared:
        matching = [v for v in campaign["Rows"] if v["ID"] == row["id"]]
        if (row["purpose"] != "representative-workload" or campaign.get("Teardown") != "PASS"
                or campaign.get("Setup") != "PASS" or campaign.get("ManifestSHA256") != digest
                or campaign.get("Commit") != record["source_commit"] or len(matching) != 1
                or campaign.get("CLIHash") != record["cli_sha256"]
                or campaign.get("SidecarHash") != record["sidecar_sha256"]
                or matching[0]["Status"] != "PASS"):
            return False
    results = record["results"]
    return ([s["ID"] for s in results] == required_steps(row, shared)
            and all(s["Status"] == "PASS" for s in results))


def read_private(path):
    info = path.lstat()
    if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid()
            or info.st_mode & 0o077 or info.st_size > 2**20):
        raise ValueError("Unsafe evidence file")
    return json.loads(path.read_bytes())


def compute_usage(row, record, campaign):
    """Approximate compute occupancy from recorded phases, in instance milliseconds."""
    steps = {step["ID"]: step.get("ElapsedMS", 0) for step in record["results"]}
    if any(type(ms) is not int or ms < 0 for ms in steps.values()):
        raise ValueError("Invalid step duration")
    if campaign is None:
        build = steps.get("image-build-and-resume", 0)
    else:
        build = sum(p["ElapsedMS"] for p in campaign.get("Phases", [])
                    if p["Name"] == "image build and resume" and p["Status"] == "PASS"
                    and row["id"] in p["Rows"])
    service = sum(steps.values()) - steps.get("image-build-and-resume", 0) - steps.get("network-edge", 0)
    overlap = steps.get("two-instance-overlap", 0)
    generator = steps.get("regional-workload-measurement", 0) + steps.get("text-only-media-rejection-and-no-fetch", 0)
    return dict(instance_type=row["instance_type"], build_ms=build, service_ms=service,
                additional_gpu_ms=overlap, generator_ms=generator)


def estimate_compute(usage, rates):
    # Prices are reviewed integer cents per instance-hour. Report incomplete
    # estimates explicitly instead of assigning zero to a missing rate.
    total = 0
    for item in usage.values():
        gpu = item["build_ms"] + item["service_ms"] + item["additional_gpu_ms"]
        for instance, ms in ((item["instance_type"], gpu), ("c6i.large", item["generator_ms"])):
            if ms:
                if instance not in rates:
                    raise ValueError("Missing rate for " + instance)
                total += rates[instance] * ms
    return (total + 3599999) // 3600000


def supervised_disposition(path, campaign):
    run = path.parent.parent
    if not campaign.get("RunnerHash") and not (run / "identity.json").exists():
        return True  # Historical harness evidence retains its original contract.
    try:
        receipt = read_private(run / "verified.json")
        identity = read_private(run / "identity.json")
        invocation = receipt["invocation"]
        if not re.fullmatch("[a-f0-9]{32}", invocation):
            return False
        archive = run / ("evidence-" + invocation + ".zip")
        info = archive.lstat()
        if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077:
            return False
        digest = hashlib.sha256()
        with archive.open("rb") as f:
            for chunk in iter(lambda: f.read(1024 * 1024), b""):
                digest.update(chunk)
        return (receipt["campaign"] == hashlib.sha256(path.read_bytes()).hexdigest()
                and receipt["identity"] == hashlib.sha256((run / "identity.json").read_bytes()).hexdigest()
                and campaign["RunnerHash"] == identity["binaries"]["workload.test"]
                and campaign["RunnerCommit"] == identity["runner"] and receipt["archive"] == digest.hexdigest())
    except (OSError, KeyError, ValueError, TypeError):
        return False


def review(data, root, retest=()):
    manifest = json.loads(data)
    digest = hashlib.sha256(data).hexdigest()
    rows = {row["id"]: row for row in manifest["rows"]}
    if not set(retest) <= set(rows):
        raise ValueError("Unknown retest row")
    passed, attention, usage = {}, set(), {}
    for directory in sorted(root.glob("*/*/evidence")):
        # Early workspaces index their original private evidence by symlink.
        if any(p.is_symlink() for p in (root, directory.parent.parent, directory.parent)):
            raise ValueError("Unexpected evidence link")
        directory = directory.resolve(strict=True)
        if not directory.is_relative_to(root.parent.resolve()) or directory.name != "evidence":
            raise ValueError("Evidence outside the qualification archive")
        path = directory / "campaign.json"
        campaign = read_private(path) if path.exists() else None
        if campaign is not None:
            if campaign.get("ManifestSHA256") != digest:
                continue
            if campaign.get("Teardown") != "PASS" or not supervised_disposition(path, campaign):
                attention.update(v["ID"] for v in campaign["Rows"] if v["ID"] in rows)
                continue
            paths = list(directory.glob("*/results.json")) + list(directory.glob("continuation-*/*/results.json"))
        else:
            paths = [directory / "results.json"] if (directory / "results.json").exists() else []
        for p in paths:
            if p.parent.is_symlink() or p.parent.parent.is_symlink():
                raise ValueError("Unexpected result link")
            result = read_private(p)
            name = result.get("row")
            if name in rows and complete(result, rows[name], manifest, digest, campaign):
                passed[name] = result["source_commit"]
                usage[name] = compute_usage(rows[name], result, campaign)
    remaining = [row for row in rows.values() if row["id"] not in passed or row["id"] in retest]
    # Use the reviewed service window as a scheduling hint only.
    remaining.sort(key=lambda row: (-row["service_minutes"], -row["max_gvt_vcpus"], row["id"]))
    return dict(manifest_sha256=digest, passed=passed, phase_usage=usage, review_cleanup=sorted(attention),
                isolated=[r["id"] for r in remaining if r["purpose"] == "internal-regression"],
                campaign=[r["id"] for r in remaining if r["purpose"] == "representative-workload"])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version")
    parser.add_argument("--retest", action="append", default=[], metavar="ROW")
    parser.add_argument("--json", action="store_true")
    parser.add_argument("--rate", action="append", default=[], metavar="TYPE=CENTS",
                        help="Estimate compute for prior passes from cents per instance-hour")
    args = parser.parse_args()
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", args.version):
        parser.error("Expected a numeric runtime version")
    source = Path(__file__).resolve().parents[2]
    name = "vllm-" + args.version
    try:
        data = (source / "qualification/campaigns" / (name + ".json")).read_bytes()
        report = review(data, source.parent / "qualification-evidence" / name, args.retest)
    except (OSError, ValueError, KeyError, TypeError, AttributeError):
        parser.error("Cannot verify the manifest or private evidence. Review the local records.")
    if args.rate:
        rates = {}
        for item in args.rate:
            name, _, raw = item.partition("=")
            if name in rates or not re.fullmatch(r"[a-z0-9]+[.][a-z0-9]+", name) or not re.fullmatch("[1-9][0-9]{0,6}", raw):
                parser.error("Expected a distinct instance type and positive cents per hour")
            rates[name] = int(raw)
        try:
            report["estimated_compute_cents"] = estimate_compute(report["phase_usage"], rates)
        except ValueError as exc:
            parser.error(str(exc))
    if args.json:
        print(json.dumps(report, indent=2))
        return
    print("Review prior passes against the candidate diff before reuse.")
    for row, commit in sorted(report["passed"].items()):
        print(f"PASS  {row}  {commit[:12]}")
    if args.rate:
        print(f"Approximate compute for passing rows only ${report['estimated_compute_cents']/100:.2f}.")
        print("Derived from phase durations. Excludes shared infrastructure, retries and retained resources.")
    if report["review_cleanup"]:
        print("Check cleanup exceptions in the runtime summary for " + ", ".join(report["review_cleanup"]))
    print("Isolated rows  " + (",".join(report["isolated"]) or "none"))
    print("Proposed shared rows  " + (",".join(report["campaign"]) or "none"))


if __name__ == "__main__":
    main()
