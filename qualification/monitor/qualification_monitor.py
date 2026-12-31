#!/usr/bin/env python3
"""Watch a local LVX Deploy qualification without contacting AWS or controlling the runner."""

import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import shutil
import stat
import sys
import time

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from qualification.scripts.qualification_queue import read_private, required_steps
from qualification.scripts.qualification_window import estimate, read_record, utc

ROOT = Path(__file__).resolve().parents[3] / "qualification-evidence"
REFRESH = 5
STALE = 30
ERRORS = (OSError, ValueError, TypeError, KeyError, AttributeError, OverflowError, IndexError)


def stamp(text):
    # Older macOS Python versions require exactly 3 or 6 fractional digits.
    text = re.sub(r"\.(\d+)(?=Z|[+-]\d\d:\d\d$)", lambda m: "." + m[1][:6].ljust(6, "0"), text)
    return datetime.fromisoformat(text.replace("Z", "+00:00")).astimezone(timezone.utc)


def clock(seconds):
    minutes, seconds = divmod(max(0, int(seconds)), 60)
    hours, minutes = divmod(minutes, 60)
    return f"{hours:02}:{minutes:02}:{seconds:02}"


def private_dir(path):
    info = path.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077:
        raise ValueError("Unsafe directory")


def optional(path):
    try:
        return read_private(path)
    except FileNotFoundError:
        return {}


def heartbeat(directory, record):
    pulse = optional(directory / "heartbeat.json")
    if pulse and pulse["RunID"] != record["RunID"]:
        raise ValueError("Mismatched heartbeat")
    return pulse


def invocation(run):
    """A continuation has its own clock, but the campaign lives in the original directory."""
    private_dir(run)
    root = run / "evidence"
    private_dir(root)
    choices = []
    for directory in [root, *root.glob("continuation-*")]:
        private_dir(directory)
        if (directory / "work-window.json").exists():
            record = read_record(directory)
            choices.append((utc(record["Initial"]["Started"]), directory))
    if not choices:
        raise FileNotFoundError("No invocation")
    return max(choices)[1]


def choose(root, now, latest=False):
    runs = []
    for candidate in root.glob("vllm-*/*/*"):
        directory = candidate / "evidence"
        try:
            run = directory.parent
            for parent in (root, run.parent.parent, run.parent):
                private_dir(parent)
            private_dir(run)
            current = optional(run / "status.json")
            if current:
                if latest or (not current["finished"] and 0 <= (now-stamp(current["at"])).total_seconds() < STALE):
                    runs.append((stamp(current["started"]), run))
                continue
            window = invocation(run)
            record = read_record(window)
            pulse = heartbeat(window, record)
            fresh = pulse and not pulse["Finished"] and 0 <= (now - stamp(pulse["At"])).total_seconds() < STALE
            if latest or fresh or (not pulse and record["Active"]):
                runs.append((utc(record["Initial"]["Started"]), run))
        except ERRORS:
            continue
    if not runs:
        raise SystemExit("No matching local runner found. Use --latest or pass the private workspace path.")
    if len(runs) > 1 and not latest:
        raise SystemExit("Multiple possible runners. Pass the workspace path to select one.")
    return max(runs)[1]


def events_at(directory, source):
    path = directory / "progress.jsonl"
    if not path.exists():
        return
    private_dir(directory)
    info = path.lstat()
    if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid()
            or info.st_mode & 0o077 or info.st_size > 8 << 20):
        raise ValueError("Unsafe event log")
    with path.open("rb") as stream:
        for line in stream:
            if not line.endswith(b"\n"):
                break  # Concurrent append. Read it on the next refresh.
            event = json.loads(line)
            if event["status"] in ("RUNNING", "RECORDED", "PASS", "FAIL", "BLOCKED"):
                yield stamp(event["time"]), source, event["status"], event["step"]


def history(root, rows, shared):
    events = []
    for directory in [root, *root.glob("continuation-*")]:
        private_dir(directory)
        events.extend(events_at(directory, "campaign" if shared else rows[0]))
        if shared:
            for row in rows:
                events.extend(events_at(directory / row, row))
    return sorted(events, key=lambda item: item[0])


def read_run(run):
    private_dir(run)
    current = optional(run / "status.json")
    supervisor = list(events_at(run, "supervisor")) if current else []
    try:
        window = invocation(run)
    except FileNotFoundError:
        if not current:
            raise
        if (run / "evidence").exists():
            private_dir(run / "evidence")
            supervisor.extend(events_at(run / "evidence", "campaign"))
            supervisor.sort(key=lambda event: event[0])
        return dict(current=current, events=supervisor, pulse={}, record={"Active": False}, window=None)
    root = run / "evidence"
    meta = read_private(run / "workspace.json")
    manifest = read_private(run / "manifest.json")
    rows = meta["rows"]
    shared = meta["mode"] == "campaign"
    if (not rows or any(not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", row) for row in rows)
            or len(set(rows)) != len(rows)):
        raise ValueError("Unexpected workload IDs")
    specs = {s["id"]: s for s in manifest["rows"]}
    record = read_record(window)
    pulse = heartbeat(window, record)
    campaign = optional(root / "campaign.json") if shared else {}
    totals = {row: len(required_steps(specs[row], shared)) for row in rows}
    # An isolated diagnostic uses the campaign for its pins, not its checklist.
    diagnostic = not shared and optional(run / "binding.json").get("diagnostic") is True
    results = {}
    for row in rows:
        directory = window / row if shared else window
        if directory.exists():
            private_dir(directory)
            report = optional(directory / "results.json")
            results[row] = report.get("results") or []
            if not shared and (diagnostic or report.get("diagnostic") is True):
                totals[row] = None
    return dict(window=window, version=manifest["runtime_version"], shared=shared, totals=totals,
                record=record, pulse=pulse, campaign=campaign, results=results,
                current=current, events=sorted(supervisor + history(root, rows, shared), key=lambda item: item[0]))


def runner_lines(data, now):
    window, record, pulse = data["window"], data["record"], data["pulse"]
    initial = record["Initial"]
    active = record["Active"]
    if pulse:
        age = int((now - stamp(pulse["At"])).total_seconds())
        if pulse["Finished"]:
            status = "Stopped"
        elif age < 0 or age >= STALE:
            status = "STALE heartbeat | runner state unknown"
        else:
            status = "Running" if active else "Finishing"
        status += f"  |  heartbeat {clock(age)} ago"
    else:
        status = "No heartbeat | work window " + ("marked open" if active else "closed")
    yield f"LVX Deploy   vLLM {data['version'].lstrip('v')}   {pulse.get('Region', '')}   {now:%H:%M:%S} UTC"
    yield f"{status}  |  run {record['RunID']}"
    end = stamp(pulse["At"]) if pulse and (pulse["Finished"] or age >= STALE) else now
    if not active:
        # The cleanup allowance is already included in the estimate.
        end = datetime.fromtimestamp((window / "work-window.json").stat().st_mtime, timezone.utc)
    elapsed = (end - utc(initial["Started"])).total_seconds()
    cents = estimate(initial, end.strftime("%Y-%m-%dT%H:%M:%SZ"))
    ceiling = record.get("CeilingCents", initial["CeilingCents"])
    limit = "uncapped" if initial.get("Uncapped") else f"ceiling ${ceiling/100:.2f}"
    yield f"Work {clock(elapsed)}  |  peak est. ${cents/100:.2f} incl. cleanup  |  {limit}"
    yield f"Cleanup allowance   ${initial['CleanupReserveCents']/100:.2f}"
    if active and not (initial.get("Uncapped") and initial["Completion"]):
        remaining = (stamp(record["Deadline"]) - now).total_seconds()
        label = "Estimated spending cutoff" if initial["Completion"] else "Work deadline"
        yield f"{label}   " + (f"in {clock(remaining)}" if remaining > 0 else "reached")
    if pulse:
        when = stamp(pulse["Checked"])
        access = f"AWS last check   {pulse['Access']} at {when:%H:%M:%S} UTC"
        if pulse.get("SSOExpires"):
            seconds = (stamp(pulse["SSOExpires"]) - now).total_seconds()
            warning = "EXPIRED" if seconds <= 0 else f"{clock(seconds)} left"
            yield access
            warning = f"Cached SSO token   {warning}"
            if seconds <= 1800 and not pulse["Finished"]:
                warning += "  CHECK LOGIN"
            yield warning
        else:
            yield access + "  |  SSO expiry unknown"
    if record.get("Requested"):
        yield f"Operator request   {record['Requested']} requested (see disposition below)"


def activity(data, now):
    campaign = data["campaign"]
    point = campaign.get("Pause") or campaign.get("Savepoint") or {}
    active = point.get("Active") or {}
    bench = active.get("Benchmark") or {}
    rows = {r["ID"]: r["Status"] for r in campaign.get("Rows") or []}
    teardown = campaign.get("Teardown", "NOT RUN")
    pulse = data["pulse"]
    stopped = pulse.get("Finished", not data["record"]["Active"])
    if data["shared"]:
        yield f"Setup {campaign.get('Setup', 'pending')}  |  Images {campaign.get('Builds', 'pending')}  |  Teardown {teardown}"
    if campaign.get("Pause"):
        yield "Verified idle pause | ongoing charges"
    elif stopped and point and not data.get("current", {}).get("disposition", "").startswith("Independent inventory clean"):
        yield "Stopped at an unverified checkpoint | resources may still be billing"
    if point:
        phase = (point.get("Change") or {}).get("Phase", "")
        yield f"Checkpoint   {point['Reason']}   {phase}"
    if point.get("Rejections"):
        when = point.get("RetryAt", "")
        yield f'Capacity rejections {point["Rejections"]}  |  ' + (
            "retry schedule exhausted" if when.startswith("0001") else "eligible at " + when)
    if active.get("Prefetch"):
        yield f"Concurrent image worker recorded for {active['Prefetch']['Row']}"
    for task in ("Scale", "Media"):
        if active.get(task):
            yield f"{task}   {active[task]['Phase']}"
    if bench:
        state = "submission unconfirmed" if bench.get("Submitting") else "command recorded" if bench.get("Command") else ""
        yield f"Benchmark   {len(bench.get('Cells') or [])}/5   {state}"
    if data["events"] and not stopped and (now - data["events"][-1][0]).total_seconds() >= 1800:
        yield "No progress event for 30+ minutes. Check the operation and access."
    yield ""
    yield f"{'WORKLOAD':<20} {'IMAGE':<15} {'ROW':<15} CHECKS"
    running = {}
    passed = {name: set() for name in data["totals"]}
    start = utc(data["record"]["Initial"]["Started"])
    for at, source, status, step in data["events"]:
        if at < start:
            continue
        key = (source, step)
        if status == "RUNNING":
            running[key] = at
        elif status != "RECORDED":
            running.pop(key, None)
        if source in passed and status == "PASS":
            passed[source].add(step)
    images = {}
    for phase in campaign.get("Phases") or []:
        if phase["Name"] in ("image build and resume", "verify built images"):
            for row in phase["Rows"]:
                images[row] = phase["Status"]
    for _, _, status, step in data["events"]:
        if step.startswith("image qual-") and status == "BLOCKED":
            row, _, outcome = step[len("image qual-"):].partition(" ")
            if images.get(row) in ("BLOCKED", "FAIL", "IN PROGRESS"):
                images[row] = outcome
    for row, total in data["totals"].items():
        results = data["results"].get(row) or []
        count = len(passed[row])
        # Reset moves the saved passes from Active to Change. A continuation's
        # own event stream only contains steps executed after recovery.
        for checkpoint in (active, point.get("Change") or {}):
            if checkpoint.get("Row") == row:
                count = max(count, len(checkpoint.get("Passed") or []))
        if results:
            count = sum(s["Status"] == "PASS" for s in results)
        status = rows.get(row, "NOT RUN")
        if not data["shared"]:
            if total is None:
                # Show observed checks only. The supervisor owns the verdict.
                status = "DIAGNOSTIC"
                total = len(results) or "?"
            elif results:
                status = "PASS" if count == total else "INCOMPLETE"
            elif running or count:
                status = "IN PROGRESS"
            for at, source, result, step in data["events"]:
                if step == "image build and resume":
                    images[row] = result
        if status == "PASS" and not results:
            count = total
        yield f"{row:<20} {images.get(row, 'NOT RUN'):<15} {status:<15} {count}/{total}"
    if not stopped and running:
        yield ""
        yield "LAST OPEN OPERATIONS"
        for (source, step), at in running.items():
            yield f"{clock((now-at).total_seconds())}  {source:<13} {step}"


def clean(line):
    return "".join(c if c.isprintable() else "?" for c in line).rstrip()


def timeline(data):
    return [clean(f"{at:%Y-%m-%d %H:%M:%S}  {source:<13} {status:<9} {step}")
            for at, source, status, step in data["events"]]


def render(data, now, width=120, height=30):
    lines = []
    state = data.get("current")
    if state:
        age = (now - stamp(state["at"])).total_seconds()
        health = "stopped" if state["finished"] else ("STALE heartbeat" if age < 0 or age >= STALE else "active")
        lines += [f'Attempt {state["attempt"]}  |  {health}  |  invocation {state["invocation"][:8]}',
                  f'{state["phase"]}  {state["outcome"]}  |  cleanup owner {state["owner"]}  |  {state["controls"]}']
        if state.get("failure"):
            lines.append("Failed phase   " + state["failure"])
        if state.get("disposition"):
            lines.append(state["disposition"])
        if state.get("exposure"):
            lines.append(state["exposure"])
        if state.get("access"):
            lines.append("Last verified access   " + state["access"] + "  |  See runner for cached expiry")
        if not state["finished"] and data["events"] and (now-data["events"][-1][0]).total_seconds() >= 1800:
            lines.append("No progress event for 30+ minutes")
    if any(step=="pre-deletion audit" and status=="FAIL" for _,_,status,step in data["events"]):
        lines.append("Pre-deletion audit failed")
    if data["window"] is not None:
        lines.extend(runner_lines(data, now))
        lines.extend(activity(data, now))
    elif state:
        lines.append("No Go work window yet  |  cached token expiry unknown")
    recent = timeline(data)
    if recent:
        lines += ["", "RECENT EVENTS   UTC", *recent[-max(1, min(10, height-len(lines)-4)):]]
    return "\n".join(clean(line)[:width] for line in lines)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    target = parser.add_mutually_exclusive_group()
    target.add_argument("workspace", type=Path, nargs="?", help="Private run folder containing workspace.json")
    target.add_argument("--latest", action="store_true", help="Open the most recently started invocation")
    parser.add_argument("--once", action="store_true", help="Print a single snapshot")
    parser.add_argument("--events", action="store_true", help="Print the full merged event history in UTC")
    args = parser.parse_args(argv)
    run = args.workspace or choose(ROOT, datetime.now(timezone.utc), args.latest)
    interactive = sys.stdout.isatty() and not (args.once or args.events)
    try:
        while True:
            data = read_run(run)
            if args.events:
                print("\n".join(timeline(data)))
                break
            size = shutil.get_terminal_size((110, 30))
            width = (size.columns or 110) - 1 if interactive else 160
            body = render(data, datetime.now(timezone.utc), width, size.lines or 30)
            if not interactive:
                print(body)
                break
            done = (data["current"]["finished"] if data.get("current")
                    else data["pulse"].get("Finished", not data["record"]["Active"]))
            print("\033[H\033[J" + body, flush=True)
            if done:
                break
            print("\nEvery 5s   Ctrl-C closes only this monitor", flush=True)
            time.sleep(REFRESH)
    except KeyboardInterrupt:
        return 0
    except ERRORS:
        print("Cannot read private qualification records. Check the workspace and file permissions.", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
