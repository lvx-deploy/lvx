#!/usr/bin/env python3
"""Sample local vLLM gauges for a disposable autoscaling benchmark.

Run on each service instance. JSONL output contains only selected numeric
samples and timestamps; Prometheus labels and other metrics are not retained.
This is a benchmark aid, not the proposed production scaling metric.
"""

import argparse
import datetime
import json
import math
import re
import sys
import time
import urllib.error
import urllib.request


METRICS = (
    "vllm:num_requests_running",
    "vllm:num_requests_waiting",
    "vllm:kv_cache_usage_perc",
)
SAMPLE = re.compile(r'^([^\s{]+)(?:\{(?:[^"\\}]|\\.|"(?:[^"\\]|\\.)*")*\})?\s+(\S+)(?:\s+\S+)?\s*$')


def parse_metrics(body):
    """Return all numeric series for each known gauge; omit labels deliberately."""
    found = {name: [] for name in METRICS}
    for line in body.splitlines():
        if not line or line.startswith("#"):
            continue
        match = SAMPLE.match(line)
        if not match or match.group(1) not in found:
            continue
        try:
            value = float(match.group(2))
        except ValueError:
            continue
        if math.isfinite(value) and value >= 0:
            found[match.group(1)].append(value)
    return found


def collect(timeout):
    # The instance-local inference endpoint is not exposed by the sidecar.
    request = urllib.request.Request("http://127.0.0.1:8000/metrics")
    # Do not route loopback requests through a machine-wide proxy.
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        with opener.open(request, timeout=timeout) as response:
            body = response.read(5_000_001)
        if len(body) > 5_000_000:
            return {"status": "error", "reason": "response_too_large"}
        values = parse_metrics(body.decode("utf-8"))
    except (urllib.error.URLError, TimeoutError, OSError, UnicodeError):
        return {"status": "error", "reason": "scrape_failed"}
    missing = [name for name, samples in values.items() if not samples]
    return {"status": "partial" if missing else "ok", "metrics": values, "missing": missing}


def collect_proxy(timeout, port):
    """Read the separate loopback benchmark proxy gauge, or mark it missing."""
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        with opener.open(f"http://127.0.0.1:{port}/metrics", timeout=timeout) as response:
            body = response.read(4097)
        if len(body) > 4096:
            raise ValueError("response too large")
        value = json.loads(body)["chat_requests_in_flight"]
        if type(value) is not int or value < 0:
            raise ValueError("invalid gauge")
        return {"status": "ok", "chat_requests_in_flight": value}
    except (urllib.error.URLError, TimeoutError, OSError, UnicodeError, ValueError, KeyError, TypeError):
        return {"status": "error", "reason": "proxy_scrape_failed"}


def positive(value):
    number = float(value)
    if not math.isfinite(number) or number <= 0:
        raise argparse.ArgumentTypeError("must be a positive finite number")
    return number


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--duration", required=True, type=positive, help="duration in seconds")
    parser.add_argument("--interval", type=positive, default=10, help="sample interval in seconds")
    parser.add_argument("--timeout", type=positive, default=3, help="scrape timeout in seconds")
    parser.add_argument("--proxy-metrics-port", type=int, help="optional loopback benchmark proxy metrics port")
    args = parser.parse_args()
    if args.proxy_metrics_port is not None and not 1 <= args.proxy_metrics_port <= 65535:
        parser.error("--proxy-metrics-port must be a valid TCP port")
    start = time.monotonic()
    sample_number = 0
    while True:
        deadline = start + sample_number * args.interval
        if sample_number and deadline >= start + args.duration:
            break
        delay = deadline - time.monotonic()
        if delay > 0:
            time.sleep(delay)
        if sample_number and time.monotonic() >= start + args.duration:
            break
        timestamp = datetime.datetime.now(datetime.timezone.utc).isoformat()
        result = collect(args.timeout)
        if args.proxy_metrics_port is not None:
            result["proxy"] = collect_proxy(args.timeout, args.proxy_metrics_port)
        print(json.dumps({"timestamp": timestamp, **result}, sort_keys=True), flush=True)
        sample_number += 1
        # A slow scrape must not cause a burst of catch-up samples.
        sample_number = max(sample_number, math.ceil((time.monotonic() - start) / args.interval))
    return 0


if __name__ == "__main__":
    sys.exit(main())
