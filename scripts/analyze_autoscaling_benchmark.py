#!/usr/bin/env python3
"""Summarize sanitized benchmark rows and aligned per-instance samples."""

import argparse
import collections
import datetime
import json
import math
import pathlib
import statistics


def timestamp(value):
    return datetime.datetime.fromisoformat(value.replace("Z", "+00:00"))


def percentile(values, fraction):
    if not values:
        return None
    ordered = sorted(values)
    return ordered[max(0, math.ceil(fraction * len(ordered)) - 1)]


def summarize(requests, instance_samples, duration):
    starts = [timestamp(r["started_at"]) for r in requests if "started_at" in r]
    if not starts:
        return {"status": "missing_request_start"}
    begin = min(starts)
    end = begin + datetime.timedelta(seconds=duration)
    completions = [timestamp(r["started_at"]) + datetime.timedelta(milliseconds=r["duration_ms"])
                   for r in requests if "started_at" in r and "duration_ms" in r]
    elapsed = (max(completions) - begin).total_seconds() if completions else 0
    successes = [r for r in requests if r.get("outcome") == "ok"]
    result = {
        "start": begin.isoformat(),
        "requests": len(requests),
        "outcomes": dict(collections.Counter(r["outcome"] for r in requests)),
        "http_statuses": dict(collections.Counter(str(r["status"]) for r in requests if "status" in r)),
        "usage_count": sum("tokens" in r for r in requests),
        "p95_first_content_ms": percentile([r["first_content_ms"] for r in requests if "first_content_ms" in r], 0.95),
        "p95_duration_ms": percentile([r["duration_ms"] for r in requests if r.get("outcome") == "ok" and "duration_ms" in r], 0.95),
        "p95_content_chunk_gap_ms": percentile([gap for r in successes for gap in r.get("content_chunk_gaps_ms", [])], 0.95),
        "elapsed_through_last_completion_s": elapsed,
        "successful_requests_per_s": len(successes) / elapsed if elapsed > 0 else None,
        "reported_output_tokens_per_s": (sum(r["tokens"]["completion_tokens"] for r in successes) / elapsed
                                         if elapsed > 0 and all("tokens" in r for r in successes) else None),
        "instances": [],
    }
    for samples in instance_samples:
        selected = [s for s in samples if begin <= timestamp(s["timestamp"]) < end]
        valid = [s for s in selected if s.get("status") == "ok" and s.get("proxy", {}).get("status") == "ok"]
        counts = [s["proxy"]["chat_requests_in_flight"] for s in valid]
        # This benchmark uses a single engine; do not silently merge extra series.
        valid_single = [s for s in valid if len(s["metrics"]["vllm:num_requests_waiting"]) == 1 and len(s["metrics"]["vllm:num_requests_running"]) == 1]
        result["instances"].append({
            "samples": len(selected),
            "valid_samples": len(valid),
            "single_engine_samples": len(valid_single),
            "mean_in_flight": statistics.mean(counts) if counts else None,
            "mean_waiting": statistics.mean(s["metrics"]["vllm:num_requests_waiting"][0] for s in valid_single) if valid_single else None,
            "mean_running": statistics.mean(s["metrics"]["vllm:num_requests_running"][0] for s in valid_single) if valid_single else None,
        })
    return result


def read_jsonl(path):
    with open(path) as source:
        return [json.loads(line) for line in source if line.strip()]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--rows", required=True, help="glob for sanitized request JSONL files")
    parser.add_argument("--samples", action="append", required=True, help="JSONL path, one per instance")
    parser.add_argument("--duration", type=float, default=60)
    args = parser.parse_args()
    if args.duration <= 0 or not math.isfinite(args.duration):
        parser.error("duration must be positive")
    samples = [read_jsonl(path) for path in args.samples]
    for path in sorted(pathlib.Path().glob(args.rows)):
        print(json.dumps({"row": path.name, **summarize(read_jsonl(path), samples, args.duration)}, sort_keys=True))


if __name__ == "__main__":
    main()
