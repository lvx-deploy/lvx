#!/usr/bin/env python3
"""Measure bounded, authenticated streaming chat workloads from a regional EC2 host.

Requires aiohttp and transformers. Output contains aggregate metrics and public
model identity only; request text, response text, keys, and IP addresses are
never printed. The caller must supply OPENAI_API_KEY privately.
"""

import argparse
import asyncio
import json
import math
import os
import re
import time
from urllib.parse import urlsplit
from urllib.request import build_opener, ProxyHandler, Request

import aiohttp

CELLS = ((512, 1), (512, 4), (512, 8), (4096, 1), (4096, 4))
WARMUP, SAMPLES, MAX_OUTPUT = 5, 30, 256
REQUEST_TIMEOUT, CELL_TIMEOUT = 120, 900
MAX_EVENT_BYTES, MAX_RESPONSE_BYTES = 65536, 4000000
REVISION = re.compile(r"^[0-9a-f]{40}$")
WARMUP_OUTCOMES = {"http_error", "request_error", "response_too_large", "invalid_stream",
                   "incomplete_stream", "missing_usage", "tokenizer_mismatch", "invalid_usage",
                   "missing_finish_reason"}
class MeasurementStageError(ValueError):
    def __init__(self, category):
        super().__init__(category)
        self.category = category


def validate_tokenizer_backend(backend, tokenizer):
    if backend == "mistral-common" and type(tokenizer).__name__ != "MistralCommonBackend":
        raise ValueError("measurement requires the Mistral tokenizer backend")
    if backend == "transformers" and type(tokenizer).__name__ == "MistralCommonBackend":
        raise ValueError("measurement requires the Transformers tokenizer backend")
    if backend not in ("transformers", "mistral-common"):
        raise ValueError("unsupported tokenizer backend")


def percentile(values, quantile):
    if not values:
        return None
    ordered = sorted(values)
    position = (len(ordered) - 1) * quantile
    low = math.floor(position)
    high = math.ceil(position)
    return round(ordered[low] + (ordered[high] - ordered[low]) * (position - low), 3)


def prompt_for(tokenizer, target, sequence):
    # The changing prefix limits misleading prefix-cache hits; every request's
    # chat template and generation marker are counted by the pinned tokenizer.
    prefix = f"Case {sequence:08x}. Summarize the following passage. "
    unit = "A quiet river flows beside a forest under the evening sky. "
    def count(n):
        text = prefix + unit * n
        ids = tokenizer.apply_chat_template([{"role": "user", "content": text}],
                tokenize=True, return_dict=False, add_generation_prompt=True, enable_thinking=False)
        return text, len(ids)
    lo, hi = 0, target * 2
    best = None
    while lo <= hi:
        mid = (lo + hi) // 2
        text, tokens = count(mid)
        if best is None or abs(tokens - target) < abs(best[1] - target):
            best = (text, tokens)
        if tokens < target:
            lo = mid + 1
        elif tokens > target:
            hi = mid - 1
        else:
            break
    if best is None or abs(best[1] - target) > 32:
        raise ValueError("pinned tokenizer could not construct the requested input length")
    return best


def verify_ec2_region(expected):
    # Bypass proxies and use IMDSv2 to establish the generator region.
    opener = build_opener(ProxyHandler({}))
    base = "http://169.254.169.254/latest"
    request = Request(base + "/api/token", method="PUT", headers={"X-aws-ec2-metadata-token-ttl-seconds": "60"})
    with opener.open(request, timeout=2) as response:
        token = response.read(4096).decode()
    request = Request(base + "/dynamic/instance-identity/document", headers={"X-aws-ec2-metadata-token": token})
    with opener.open(request, timeout=2) as response:
        doc = json.loads(response.read(65536))
    if doc.get("region") != expected or not doc.get("instanceType") or not doc.get("instanceId"):
        raise ValueError("load generator is not an identified EC2 instance in the approved region")
    return {"region": expected, "instance_type": doc["instanceType"]}


async def request(session, url, model, prompt, expected_tokens, disable_thinking=True):
    start = time.monotonic()
    first = None
    last = None
    gaps = []
    usage = None
    finish_reason = None
    done = False
    total = 0
    status = None
    outcome = "request_error"
    body = {"model": model, "messages": [{"role": "user", "content": prompt}],
            "max_tokens": MAX_OUTPUT, "stream": True,
            "stream_options": {"include_usage": True}}
    if disable_thinking:
        body["chat_template_kwargs"] = {"enable_thinking": False}
    try:
        async with session.post(url, json=body, allow_redirects=False,
                                timeout=aiohttp.ClientTimeout(total=REQUEST_TIMEOUT)) as response:
            status = response.status
            if status != 200:
                return {"outcome": "http_error", "status": status}
            async for raw in response.content:
                total += len(raw)
                if len(raw) > MAX_EVENT_BYTES or total > MAX_RESPONSE_BYTES:
                    return {"outcome": "response_too_large", "status": status}
                line = raw.decode("utf-8", errors="replace").strip()
                if not line.startswith("data:"):
                    continue
                payload = line[5:].strip()
                if payload == "[DONE]":
                    done = True
                    continue
                try:
                    event = json.loads(payload)
                except (ValueError, TypeError):
                    return {"outcome": "invalid_stream", "status": status}
                if not isinstance(event, dict):
                    return {"outcome": "invalid_stream", "status": status}
                if event.get("usage") is not None:
                    usage = event["usage"]
                for choice in event.get("choices") or []:
                    if not isinstance(choice, dict):
                        return {"outcome": "invalid_stream", "status": status}
                    if choice.get("finish_reason") is not None:
                        finish_reason = choice["finish_reason"]
                    delta = choice.get("delta") or {}
                    if isinstance(delta, dict) and delta.get("content"):
                        now = time.monotonic()
                        if first is None:
                            first = now
                        if last is not None:
                            gaps.append((now - last) * 1000)
                        last = now
            if not done or first is None or not isinstance(usage, dict):
                outcome = "incomplete_stream"
            elif type(usage.get("prompt_tokens")) is not int or type(usage.get("completion_tokens")) is not int:
                outcome = "missing_usage"
            elif usage["prompt_tokens"] != expected_tokens:
                outcome = "tokenizer_mismatch"
            elif usage["completion_tokens"] <= 0 or usage["completion_tokens"] > MAX_OUTPUT:
                outcome = "invalid_usage"
            elif finish_reason not in ("stop", "length"):
                outcome = "missing_finish_reason"
            else:
                outcome = "ok"
    except (aiohttp.ClientError, asyncio.TimeoutError, UnicodeError):
        outcome = "request_error"
    end = time.monotonic()
    result = {"outcome": outcome, "status": status, "duration_ms": (end - start) * 1000,
              "first_content_ms": (first - start) * 1000 if first is not None else None,
              "chunk_gaps_ms": gaps, "expected_prompt_tokens": expected_tokens}
    if isinstance(usage, dict):
        for key in ("prompt_tokens", "completion_tokens"):
            if type(usage.get(key)) is int:
                result[key] = usage[key]
    if finish_reason in ("stop", "length"):
        result["finish_reason"] = finish_reason
    return result


def summarize(records, wall_seconds, target, concurrency):
    if len(records) != SAMPLES or wall_seconds <= 0:
        raise ValueError("measurement cell did not finish its requested sample count")
    successful = [r for r in records if r.get("outcome") == "ok"]
    failures = {}
    for r in records:
        if r.get("outcome") != "ok":
            failures[r.get("outcome", "unknown")] = failures.get(r.get("outcome", "unknown"), 0) + 1
    def range_for(key):
        values = [r[key] for r in successful if key in r]
        return {"min": min(values), "max": max(values)} if values else None
    ttft = [r["first_content_ms"] for r in successful if r.get("first_content_ms") is not None]
    latency = [r["duration_ms"] for r in successful]
    gaps = [gap for r in successful for gap in r.get("chunk_gaps_ms", [])]
    return {"target_input_tokens": target, "max_output_tokens": MAX_OUTPUT, "concurrency": concurrency,
            "requests": len(records), "successes": len(successful), "failures": failures,
            "early_eos": sum(r.get("finish_reason") == "stop" for r in successful),
            "prompt_tokens": range_for("prompt_tokens"), "completion_tokens": range_for("completion_tokens"),
            "ttft_ms": {"p50": percentile(ttft, .5), "p95": percentile(ttft, .95)},
            "latency_ms": {"p50": percentile(latency, .5), "p95": percentile(latency, .95)},
            # SSE chunks are not necessarily individual tokens.
            "inter_chunk_ms": {"p50": percentile(gaps, .5), "p95": percentile(gaps, .95)},
            "output_tokens_per_second": round(sum(r.get("completion_tokens", 0) for r in successful) / wall_seconds, 3),
            "successful_requests_per_second": round(len(successful) / wall_seconds, 3),
            "measurement_seconds": round(wall_seconds, 3)}


async def run_cell(session, endpoint, model, tokenizer, target, concurrency, sequence, disable_thinking=True):
    deadline = time.monotonic() + CELL_TIMEOUT
    try:
        prompts = [prompt_for(tokenizer, target, sequence + i) for i in range(WARMUP + SAMPLES)]
    except ValueError as exc:
        raise MeasurementStageError("prompt_construction_failure") from exc
    # Warmup is excluded from measurement but must succeed.
    for prompt, tokens in prompts[:WARMUP]:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise MeasurementStageError("warmup_timeout")
        try:
            result = await asyncio.wait_for(request(session, endpoint, model, prompt, tokens, disable_thinking), remaining)
        except asyncio.TimeoutError as exc:
            raise MeasurementStageError("warmup_timeout") from exc
        if result["outcome"] != "ok":
            outcome = result["outcome"] if result["outcome"] in WARMUP_OUTCOMES else "request_error"
            raise MeasurementStageError("warmup_" + outcome)
    semaphore = asyncio.Semaphore(concurrency)
    async def one(pair):
        async with semaphore:
            return await request(session, endpoint, model, *pair, disable_thinking)
    start = time.monotonic()
    tasks = [asyncio.create_task(one(p)) for p in prompts[WARMUP:]]
    try:
        _, pending = await asyncio.wait(tasks, timeout=max(0, deadline - time.monotonic()))
    finally:
        pending = [task for task in tasks if not task.done()]
        for task in pending:
            task.cancel()
        await asyncio.gather(*pending, return_exceptions=True)
    records = []
    for task in tasks:
        if task.cancelled():
            records.append({"outcome": "cancelled_cell_timeout"})
        elif task.exception() is not None:
            records.append({"outcome": "request_error"})
        else:
            records.append(task.result())
    return summarize(records, time.monotonic() - start, target, concurrency)


async def run(endpoint, model, tokenizer, disable_thinking=True, cell=None):
    key = os.environ.get("OPENAI_API_KEY", "")
    if not key:
        raise ValueError("OPENAI_API_KEY must be provided privately")
    connector = aiohttp.TCPConnector(limit=8)
    async with aiohttp.ClientSession(headers={"Authorization": "Bearer " + key}, connector=connector,
                                     trust_env=False, raise_for_status=False) as session:
        cells = []
        for index, (target, concurrency) in enumerate(CELLS):
            if cell is not None and index != cell:
                continue
            try:
                cells.append(await run_cell(session, endpoint, model, tokenizer, target, concurrency, index * 1000, disable_thinking))
            except (ValueError, asyncio.TimeoutError) as exc:
                # Never persist exception contents, request data or response bodies.
                category = exc.category if isinstance(exc, MeasurementStageError) else "warmup_or_tokenizer_failure"
                cells.append({"target_input_tokens": target, "max_output_tokens": MAX_OUTPUT,
                              "concurrency": concurrency, "requests": 0, "successes": 0,
                              "failures": {category: 1}})
        return cells


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--endpoint", required=True)
    parser.add_argument("--model", required=True)
    parser.add_argument("--tokenizer-repo", required=True)
    parser.add_argument("--tokenizer-revision", required=True)
    parser.add_argument("--region", required=True)
    parser.add_argument("--tokenizer-backend", choices=("transformers", "mistral-common"), required=True)
    parser.add_argument("--standard-chat", action="store_true", help="omit Qwen-specific thinking controls")
    parser.add_argument("--cell", type=int, choices=range(len(CELLS)),
                        help="run one case with its original deterministic sequence offset")
    args = parser.parse_args()
    parsed = urlsplit(args.endpoint)
    if parsed.scheme not in ("http", "https") or not parsed.hostname or parsed.username or parsed.password or parsed.query or parsed.fragment or not parsed.path.endswith("/v1/chat/completions"):
        parser.error("endpoint must be a chat completions URL without embedded credentials or query")
    if not REVISION.fullmatch(args.tokenizer_revision):
        parser.error("tokenizer revision must be an immutable 40-character commit")
    try:
        host = verify_ec2_region(args.region)
        import transformers
        tokenizer = transformers.AutoTokenizer.from_pretrained(args.tokenizer_repo, revision=args.tokenizer_revision, trust_remote_code=False)
        validate_tokenizer_backend(args.tokenizer_backend, tokenizer)
        cells = asyncio.run(run(args.endpoint, args.model, tokenizer, not args.standard_chat, args.cell))
        result = {"generator": host, "tokenizer_repo": args.tokenizer_repo,
                  "tokenizer_revision": args.tokenizer_revision, "tokenizer_backend": args.tokenizer_backend, "transformers_version": transformers.__version__,
                  "warmup_per_cell": WARMUP, "samples_per_cell": SAMPLES, "cells": cells}
        print(json.dumps(result, sort_keys=True))
        return 1 if any(cell["failures"] for cell in cells) else 0
    except (ValueError, OSError, ImportError, aiohttp.ClientError):
        print(json.dumps({"error": "qualification workload measurement did not complete"}))
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
