#!/usr/bin/env python3
# Copyright 2026 Lucas Verdante
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at http://www.apache.org/licenses/LICENSE-2.0
# Unless required by applicable law or agreed to in writing, software distributed
# under the License is distributed on an "AS IS" BASIS, WITHOUT WARRANTIES OR
# CONDITIONS OF ANY KIND, either express or implied.

"""Collect bounded, sanitized AWS state for a disposable scaling experiment.

Output is JSONL and contains resource IDs and AWS diagnostic messages, never
request content or credentials. This observes; it does not change capacity.
"""
import argparse
import datetime
import json
import subprocess
import time


def call(region, *args):
    proc = subprocess.run(["aws", "--region", region, *args, "--output", "json"],
                          capture_output=True, text=True, timeout=20, check=False)
    if proc.returncode:
        raise RuntimeError(f"aws {args[0]} {args[1]} failed: {proc.stderr.strip()}")
    return json.loads(proc.stdout)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--region", required=True)
    p.add_argument("--asg", required=True)
    p.add_argument("--target-group", required=True)
    p.add_argument("--project-id", required=True)
    p.add_argument("--service-id", required=True)
    p.add_argument("--seconds", type=int, required=True)
    p.add_argument("--interval", type=int, default=30)
    a = p.parse_args()
    if a.seconds <= 0 or a.interval <= 0:
        p.error("seconds and interval must be positive")
    end = time.monotonic() + a.seconds
    while time.monotonic() < end:
        now = datetime.datetime.now(datetime.timezone.utc)
        row = {"at": now.isoformat(), "errors": []}
        commands = {
            "groups": ("autoscaling", "describe-auto-scaling-groups", "--auto-scaling-group-names", a.asg),
            "activities": ("autoscaling", "describe-scaling-activities", "--auto-scaling-group-name", a.asg, "--max-items", "20"),
            "targets": ("elbv2", "describe-target-health", "--target-group-arn", a.target_group),
            "policies": ("autoscaling", "describe-policies", "--auto-scaling-group-name", a.asg),
            "metric": ("cloudwatch", "get-metric-statistics", "--namespace", "LVXDeploy/Service", "--metric-name", "ChatRequestsInFlightPerHealthyTargetMean", "--dimensions", "Name=ProjectId,Value=" + a.project_id, "Name=ServiceId,Value=" + a.service_id, "--start-time", (now-datetime.timedelta(minutes=6)).isoformat(), "--end-time", now.isoformat(), "--period", "60", "--statistics", "Average", "SampleCount"),
        }
        for name, args in commands.items():
            try:
                row[name] = call(a.region, *args)
            except (RuntimeError, subprocess.TimeoutExpired, ValueError) as exc:
                row["errors"].append({"source": name, "error": str(exc)})
        names = [alarm.get("AlarmName") for pol in row.get("policies", {}).get("ScalingPolicies", []) for alarm in pol.get("Alarms", []) if alarm.get("AlarmName")]
        if names:
            try:
                row["alarms"] = call(a.region, "cloudwatch", "describe-alarms", "--alarm-names", *names)
            except (RuntimeError, subprocess.TimeoutExpired, ValueError) as exc:
                row["errors"].append({"source": "alarms", "error": str(exc)})
        print(json.dumps(row, separators=(",", ":")), flush=True)
        time.sleep(min(a.interval, max(0, end-time.monotonic())))


if __name__ == "__main__":
    main()
