#!/usr/bin/env python3
"""Rate-controlled synthetic chat load for the autoscaling baseline.

Requires aiohttp. Prints sanitized per-request JSONL; never prints request or
response content, authentication material, or error bodies.
"""

import argparse
import asyncio
import json
import math
import os
import time
from datetime import datetime, timezone

import aiohttp


def positive(value):
    number = float(value)
    if not math.isfinite(number) or number <= 0:
        raise argparse.ArgumentTypeError("must be a positive finite number")
    return number


def content_chunk(payload):
    """True only for a streamed chat chunk containing nonempty text."""
    try:
        obj = json.loads(payload)
        return any(choice.get("delta", {}).get("content") for choice in obj.get("choices", []))
    except (ValueError, AttributeError, TypeError):
        return False


def token_usage(payload):
    try:
        obj = json.loads(payload)
        usage = obj.get("usage") or {}
        prompt = usage.get("prompt_tokens")
        completion = usage.get("completion_tokens")
        if type(prompt) is int and type(completion) is int and prompt >= 0 and completion >= 0:
            return {"prompt_tokens": prompt, "completion_tokens": completion}
    except (ValueError, AttributeError, TypeError):
        pass
    return None


async def request(session, url, body, timeout):
    start = time.monotonic()
    record = {"started_at": datetime.now(timezone.utc).isoformat(), "stream": body["stream"]}
    first = None
    last = None
    gaps = []
    stream_done = False
    try:
        async with session.post(url, json=body, timeout=aiohttp.ClientTimeout(total=timeout), allow_redirects=False) as response:
            record["status"] = response.status
            if response.status == 200 and body["stream"]:
                async for raw in response.content:
                    line = raw.decode("utf-8", errors="replace").strip()
                    if line == "data: [DONE]":
                        stream_done = True
                    if line.startswith("data:"):
                        usage = token_usage(line[5:].strip())
                        if usage is not None:
                            record["tokens"] = usage
                    if line.startswith("data:") and content_chunk(line[5:].strip()):
                        now = time.monotonic()
                        if first is None:
                            first = now
                        if last is not None:
                            gaps.append(round((now - last) * 1000, 3))
                        last = now
            elif response.status == 200:
                # Parse bounded response in memory for counts; never log content.
                parts = bytearray()
                async for chunk in response.content.iter_chunked(65536):
                    parts.extend(chunk)
                    if len(parts) > 4_000_000:
                        break
                if len(parts) > 4_000_000:
                    record["response_too_large"] = True
                else:
                    usage = token_usage(parts)
                    if usage is not None:
                        record["tokens"] = usage
            else:
                async for _ in response.content.iter_chunked(65536):
                    pass
            record["outcome"] = "ok" if response.status == 200 else "http_error"
            if response.status == 200 and body["stream"] and not stream_done:
                record["outcome"] = "incomplete_stream"
            if record.get("response_too_large"):
                record["outcome"] = "response_too_large"
    except (aiohttp.ClientError, asyncio.TimeoutError):
        record["outcome"] = "request_error"
    end = time.monotonic()
    record["duration_ms"] = round((end - start) * 1000, 3)
    if first is not None:
        record["first_content_ms"] = round((first - start) * 1000, 3)
        record["content_chunk_gaps_ms"] = gaps
    return record


async def run(args):
    key = os.environ.get("OPENAI_API_KEY", "")
    if not key:
        raise ValueError("OPENAI_API_KEY must be set privately")
    headers = {"Authorization": "Bearer " + key}
    # No redirects: never forward credentials to an unintended endpoint.
    connector = aiohttp.TCPConnector(limit=args.max_in_flight)
    async with aiohttp.ClientSession(headers=headers, connector=connector, trust_env=False,
                                     raise_for_status=False) as session:
        active = set()
        start = time.monotonic()
        count = math.ceil(args.duration * args.rate)
        for i in range(count):
            scheduled = start + i / args.rate
            await asyncio.sleep(max(0, scheduled - time.monotonic()))
            # Never queue late arrivals or hide generator saturation.
            if time.monotonic() - scheduled > args.max_schedule_lag or len(active) >= args.max_in_flight:
                print(json.dumps({"outcome": "generator_skipped", "sequence": i}), flush=True)
                continue
            stream = args.workload in ("stream", "mixed-stream") or (args.workload == "mixed" and i % 2 == 1)
            multiplier = args.mixed_long_multiplier if args.workload == "mixed-stream" and i % 2 else 1
            prompt = ("Describe a natural landscape using concise details. " * args.prompt_repetitions * multiplier) + str(i)
            body = {"model": args.model, "messages": [{"role": "user", "content": prompt}],
                    "max_tokens": args.max_tokens * multiplier, "stream": stream}
            if args.min_tokens:
                body["min_tokens"] = args.min_tokens * multiplier
            if stream:
                body["stream_options"] = {"include_usage": True}
            task = asyncio.create_task(request(session, args.endpoint, body, args.timeout))
            active.add(task)
            def completed(t, sequence=i):
                active.discard(t)
                result = t.result()
                result["sequence"] = sequence
                print(json.dumps(result, sort_keys=True), flush=True)
            task.add_done_callback(completed)
        if active:
            await asyncio.gather(*active)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--endpoint", required=True, help="full /v1/chat/completions URL")
    parser.add_argument("--model", required=True, help="served model name")
    parser.add_argument("--duration", required=True, type=positive, help="offering duration in seconds")
    parser.add_argument("--rate", required=True, type=positive, help="offered requests per second")
    parser.add_argument("--workload", choices=("stream", "nonstream", "mixed", "mixed-stream"), required=True)
    parser.add_argument("--max-tokens", type=int, default=128)
    parser.add_argument("--min-tokens", type=int, default=0, help="vLLM minimum output tokens; 0 leaves runtime default")
    parser.add_argument("--prompt-repetitions", type=int, default=1)
    parser.add_argument("--mixed-long-multiplier", type=int, default=4)
    parser.add_argument("--max-in-flight", type=int, default=128)
    parser.add_argument("--timeout", type=positive, default=300)
    parser.add_argument("--max-schedule-lag", type=positive, default=0.25)
    args = parser.parse_args()
    if min(args.max_tokens, args.prompt_repetitions, args.max_in_flight, args.mixed_long_multiplier) < 1:
        parser.error("integer limits must be positive")
    if args.min_tokens < 0 or args.min_tokens > args.max_tokens:
        parser.error("--min-tokens must be between 0 and --max-tokens")
    from urllib.parse import urlsplit
    parsed = urlsplit(args.endpoint)
    if parsed.scheme not in ("http", "https") or not parsed.hostname or parsed.username or parsed.password or parsed.query or parsed.fragment or not parsed.path.endswith("/v1/chat/completions"):
        parser.error("endpoint must be an HTTP(S) chat completions URL without credentials or query")
    try:
        asyncio.run(run(args))
    except ValueError as exc:
        parser.error(str(exc))


if __name__ == "__main__":
    main()
