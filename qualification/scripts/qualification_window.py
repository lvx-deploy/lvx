#!/usr/bin/env python3
"""Check limits or control an active LVX Deploy qualification runner."""

import argparse
from datetime import datetime, timezone, timedelta
import json
import os
from pathlib import Path
import re
import socket
import stat
import sys

PREFIX = "LVX_E2E_AWS_WORKLOAD_"


def utc(value):
    if not re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ", value):
        raise ValueError("Use UTC timestamps in YYYY-MM-DDTHH:MM:SSZ format")
    return datetime.fromisoformat(value[:-1] + "+00:00")


def estimate(initial, deadline):
    seconds = int((utc(deadline) - utc(initial["Started"])).total_seconds())
    return (initial["FixedEnvelopeCents"] + initial["CleanupReserveCents"]
            + (seconds * initial["HourlyEnvelopeCents"] + 3599) // 3600)


def check(env):
    def number(key, maximum):
        raw = env.get(PREFIX + key, "")
        if not raw.isascii() or not raw.isdigit() or not 0 < int(raw) <= maximum:
            raise ValueError(f"Check {PREFIX}{key}")
        return int(raw)

    started = env[PREFIX + "STARTED_UTC"]
    deadline = env.get(PREFIX + "DEADLINE_UTC", "")
    completion = not deadline and not env.get(PREFIX + "APPROVED_MINUTES", "")
    cleanup = number("CLEANUP_MINUTES", 720)
    budget = dict(Started=started, FixedEnvelopeCents=number("FIXED_CENTS", 1000000),
                  HourlyEnvelopeCents=number("HOURLY_CENTS", 1000000),
                  CleanupReserveCents=number("RESERVE_CENTS", 1000000))
    uncapped = env.get(PREFIX + "UNCAPPED", "")
    if uncapped not in ("", "1") or (uncapped and env.get(PREFIX + "CEILING_USD")):
        raise ValueError("Choose a spending ceiling or explicit UNCAPPED=1")
    if uncapped:
        now = datetime.now(timezone.utc)
        if not completion and utc(deadline) - utc(started) != timedelta(minutes=number("APPROVED_MINUTES", 1440)):
            raise ValueError("Configured window differs from the approved duration")
        if now < utc(started) or (not completion and now >= utc(deadline)):
            raise ValueError("Work window is not active")
        mode = "No work deadline. Use go test -timeout 0." if completion else f"Deadline {deadline}."
        print(f"{mode} No spending ceiling. Cleanup {cleanup} minutes. "
              f"Maximum hourly estimate ${budget['HourlyEnvelopeCents']/100:.2f}.")
        return
    ceiling = number("CEILING_USD", 10000)
    available = ceiling * 100 - budget["FixedEnvelopeCents"] - budget["CleanupReserveCents"]
    if available <= 1:
        raise ValueError("No work budget remains after fixed costs and cleanup")
    if completion:
        seconds = (available - 1) * 3600 // budget["HourlyEnvelopeCents"]
        deadline = (utc(started) + timedelta(seconds=seconds)).strftime("%Y-%m-%dT%H:%M:%SZ")
        mode = f"Run to completion. Estimated spending cutoff {deadline}."
    else:
        minutes = number("APPROVED_MINUTES", 1440)
        if utc(deadline) - utc(started) != timedelta(minutes=minutes):
            raise ValueError("Configured window differs from the approved duration")
        mode = f"Approved and configured {minutes} minutes, through {deadline}."
    if not utc(started) <= datetime.now(timezone.utc) < utc(deadline):
        raise ValueError("Work window is not active")
    total = estimate(budget, deadline)
    if total > ceiling * 100:
        raise ValueError("Full work window and cleanup exceed the spending ceiling")
    print(f"{mode} "
          f"Cleanup {cleanup} minutes and ${budget['CleanupReserveCents']/100:.2f} reserved. "
          f"Total estimate ${total/100:.2f} including cleanup, ceiling ${ceiling}.")
    if completion:
        return
    limit = min(86400, available * 3600 // budget["HourlyEnvelopeCents"])
    extra_minutes, seconds = divmod(limit - minutes * 60, 60)
    print(f"At most {extra_minutes}m {seconds}s extra under the budget and 24-hour limit. "
          "Extensions require approval and room in the test timeout.")


def read_record(directory):
    path = directory / "work-window.json"
    for item, expected in [(directory, stat.S_ISDIR), (path, stat.S_ISREG)]:
        info = item.lstat()
        if not expected(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077:
            raise ValueError("Use the private evidence directory for this invocation")
    record = json.loads(path.read_text(encoding="utf-8"))
    if not re.fullmatch("[a-f0-9]{32}", record["RunID"]):
        raise ValueError("Invalid work window identity")
    return record


def checkpoint_status(directory):
    # Continuations still publish to the original private campaign.json.
    parent = directory.parent if directory.name.startswith("continuation-") else directory
    path = parent / "campaign.json"
    if not path.exists():
        return
    info = path.lstat()
    if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid()
            or info.st_mode & 0o077 or info.st_size > 1 << 20):
        raise ValueError("Unsafe campaign record")
    campaign = json.loads(path.read_text(encoding="utf-8"))
    rows = campaign.get("Rows") or []
    if rows:
        print(f"Service rows passed {sum(r['Status'] == 'PASS' for r in rows)} of {len(rows)}.")
    if campaign.get("Teardown") == "NOT RUN" and not campaign.get("Pause"):
        age = int((datetime.now(timezone.utc).timestamp() - info.st_mtime) // 60)
        if age >= 30:
            print(f"No recorded progress for {age} minutes. Check the active operation and AWS access.")
    if campaign.get("Pause"):
        print("Verified idle pause. Infrastructure charges continue.")
        return
    point = campaign.get("Savepoint")
    if not point:
        print("No current recovery point.")
        return
    change = point.get("Change")
    if change:
        phases = {
            "network provisioning": ("network edit", "network planned", "network submitted", "network settled"),
            "row removal": ("reset requested", "reset planned", "reset deployed", "row absent"),
            "project teardown": ("cleanup requested", "generator removed", "cascade requested",
                                 "cascade complete", "inventory pending"),
        }
        reason = point.get("Reason")
        phase = change.get("Phase")
        if reason not in phases or phase not in phases[reason]:
            raise ValueError("Unknown campaign change")
        print(f"Saved {reason} step ({phase}). Resources may be billing.")
        if reason == "project teardown":
            print("Cleanup only. Verify final inventory.")
        print("Confirm the runner has stopped before continuing.")
        return
    active = point.get("Active")
    if not active:
        print("Saved project boundary. Verify resources before recovery.")
        return
    if active.get("Prefetch"):
        print("A queued image worker may be billing alongside the service. Verify both before recovery.")
    if active.get("Build"):
        print("Image watch saved. Build workers may be billing.")
    else:
        count = len(active.get("Passed") or [])
        bench = active.get("Benchmark") or {}
        cells = len(bench.get("Cells") or [])
        print(f"Saved {count} service steps and {cells} of 5 benchmark cells. "
              "Compute and a public route may still be active.")
        for key, phases in (
            ("Media", ("starting", "ready", "checked", "stopping", "clean")),
            ("Scale", ("original fleet verified", "rebalance suspended", "scale up planned",
                       "scale up requested", "second instance identified", "second instance healthy",
                       "second startup verified", "overlap inference passed", "scale down planned",
                       "scale down requested", "one instance healthy", "single instance inference passed",
                       "restoring rebalance", "rebalance restored")),
        ):
            if active.get(key):
                phase = active[key].get("Phase")
                if phase not in phases:
                    raise ValueError("Unknown service checkpoint")
                print(f"{key} step saved ({phase}).")
        if bench.get("Submitting"):
            print("Unconfirmed submission. Reconcile the command before cleanup.")
        elif bench.get("Command"):
            print("Saved benchmark command receipt.")
    print("Confirm the runner has stopped before recovery or cleanup.")


def expired(record):
    return (not record["Active"] or
            (not (record["Initial"].get("Uncapped") and record["Initial"]["Completion"])
             and datetime.now(timezone.utc) >= utc(record["Deadline"])))


def control(args, record):
    if expired(record):
        raise ValueError("Work window has closed")
    if record["Requested"] and not (args.command == "abort" and record["Requested"] == "pause"):
        raise ValueError("A stop has already been requested")
    request = dict(Action=args.command, Previous=record["Deadline"], Approve=True)
    if args.command == "raise":
        initial = record["Initial"]
        old = record["CeilingCents"]
        if initial.get("Uncapped") or not old < args.usd * 100 <= 1000000:
            raise ValueError("Choose a larger finite spending ceiling up to $10000")
        print(f"Proposed total ceiling ${old/100:.2f} to ${args.usd}.")
        if initial["Completion"]:
            available = args.usd*100 - initial["FixedEnvelopeCents"] - initial["CleanupReserveCents"]
            until = utc(initial["Started"]) + timedelta(seconds=(available-1)*3600//initial["HourlyEnvelopeCents"])
            if record["Outer"] != "0001-01-01T00:00:00Z" and until + timedelta(minutes=record["CleanupMinutes"]) > datetime.fromisoformat(record["Outer"].replace("Z", "+00:00")):
                raise ValueError("Test timeout cannot cover that increase and cleanup")
            print(f"Proposed spending cutoff {until.isoformat()}.")
        else:
            print("Explicit work deadline stays unchanged.")
        if not args.approve:
            print("Preview only. After explicit approval, repeat with --approve and --run-id.")
            return
        request.update(PreviousCents=old, CeilingCents=args.usd*100)
    elif args.command == "extend":
        if record["Initial"]["Completion"] or not utc(record["Deadline"]) < utc(args.until) <= utc(record["Latest"]):
            raise ValueError("Choose a later explicit deadline within the displayed limit")
        cost = estimate(record["Initial"], args.until)
        print(f"Proposed deadline {args.until}, total estimate including cleanup ${cost/100:.2f}.")
        if not args.approve:
            print("Preview only. After explicit approval, repeat with --approve and --run-id.")
            return
        request["Until"] = args.until
    elif args.command == "pause":
        if not record["CanPause"] or not args.approve_idle_charges:
            raise ValueError("Pause requires a remaining shared checkpoint and approval for ongoing charges")
        request["RetainIdle"] = True
    if args.run_id != record["RunID"]:
        raise ValueError("Specify the approved invocation's exact --run-id")
    request["RunID"] = args.run_id
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as client:
        client.settimeout(5)
        client.connect(f"/tmp/lvx-window-{args.run_id}/control")
        client.sendall(json.dumps(request).encode() + b"\n")
        with client.makefile("rb") as reply:
            response = reply.readline(512)
    if response != b"accepted\n":
        raise ValueError("Request not confirmed. Check the runner log and current state")
    updated = read_record(args.directory)
    if args.command in ("pause", "abort"):
        if updated["RunID"] != args.run_id or updated["Requested"] != args.command:
            raise ValueError("Verify the operator request in the runner log")
        if args.command == "pause":
            print("Pause queued. Check campaign.json for a verified Pause. Idle charges continue if retained.")
        else:
            print("Abort requested. Wait for teardown and verify final inventory.")
        return
    if args.command == "raise":
        if updated["RunID"] != args.run_id or updated["CeilingCents"] != request["CeilingCents"]:
            raise ValueError("Check the runner's spending approval record")
        print(f"Runner confirmed the new total ceiling ${args.usd}.")
        return
    if updated["RunID"] != args.run_id or not any(
            item["Previous"] == request["Previous"] and item["Until"] == args.until
            for item in updated["Changes"]):
        raise ValueError("Check the runner's approval record before assuming an extension")
    print(f"Runner confirmed the new deadline {args.until}.")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("check", help="Verify the exported qualification limits before bootstrap")
    status = commands.add_parser("status", help="Read this invocation's recorded limits")
    extension = commands.add_parser("extend", help="Preview or approve a new work deadline")
    abort = commands.add_parser("abort", help="Cancel work and start full project teardown")
    pause = commands.add_parser("pause", help="Drain to a verified shared checkpoint with ongoing charges")
    for command in (abort, pause):
        command.add_argument("--run-id", required=True, help="Exact ID from status")
    pause.add_argument("--approve-idle-charges", action="store_true", required=True,
                       help="Confirm approval for continuing charges until resume or cleanup")
    increase = commands.add_parser("raise", help="Preview or approve a higher total dollar ceiling")
    increase.add_argument("--usd", type=int, required=True)
    increase.add_argument("--run-id")
    increase.add_argument("--approve", action="store_true")
    for command in (status, extension, abort, pause, increase):
        command.add_argument("directory", type=Path, help="Invocation evidence directory")
    extension.add_argument("--until", required=True, help="New UTC deadline")
    extension.add_argument("--run-id")
    extension.add_argument("--approve", action="store_true", help="Confirm explicit maintainer approval")
    args = parser.parse_args(argv)
    try:
        if args.command == "check":
            check(os.environ)
            return 0
        record = read_record(args.directory)
        initial = record["Initial"]
        print(f"Run {record['RunID']}  Cleanup {record['CleanupMinutes']} min")
        if initial.get("Uncapped"):
            print("No spending ceiling.")
        if initial["Completion"] and initial.get("Uncapped"):
            print("No work deadline.")
        elif initial["Completion"]:
            print(f"Run to completion. Estimated spending cutoff {record['Deadline']}.")
        else:
            print(f"Deadline {record['Deadline']}  Latest allowed {record['Latest']}")
        if not initial.get("Uncapped"):
            ceiling = record.get("CeilingCents", initial["CeilingCents"])
            print(f"Estimate through cutoff including cleanup ${estimate(initial, record['Deadline'])/100:.2f}, "
                  f"ceiling ${ceiling/100:.2f}.")
        if record["Active"]:
            now = datetime.now(timezone.utc).replace(microsecond=0)
            if now >= utc(initial["Started"]):
                estimate_now = estimate(initial, now.strftime("%Y-%m-%dT%H:%M:%SZ"))
                print(f"Elapsed estimate including fixed costs and cleanup ${estimate_now/100:.2f}. "
                      "This uses peak rates throughout.")
        if record["Requested"]:
            print(f"Requested {record['Requested']} at {record['RequestedAt']}. Check the final result.")
        if args.command == "status":
            checkpoint_status(args.directory)
        if args.command != "status":
            control(args, record)
        elif expired(record):
            print("Work window closed.")
        elif record["CanPause"]:
            print("A pause can be requested at the next verified idle checkpoint.")
        return 0
    except (OSError, KeyError, TypeError, ValueError, OverflowError) as error:
        if isinstance(error, ValueError) and not isinstance(error, json.JSONDecodeError):
            print(error, file=sys.stderr)
        else:
            print("Cannot verify window. Check the configuration, runner and evidence directory.",
                  file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
