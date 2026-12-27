import json
import os
import re
import subprocess
import sys
import time


def format_duration(seconds):
    seconds = max(0, int(round(seconds)))
    if seconds < 60:
        return f"{seconds}s"
    minutes, seconds = divmod(seconds, 60)
    if minutes < 60:
        return f"{minutes}m{seconds}s" if seconds else f"{minutes}m"
    hours, minutes = divmod(minutes, 60)
    if minutes == 0 and seconds == 0:
        return f"{hours}h"
    if seconds == 0:
        return f"{hours}h{minutes}m"
    return f"{hours}h{minutes}m{seconds}s"


def read_timestamp(path, default):
    try:
        with open(path, encoding="utf-8") as timestamp_file:
            return float(timestamp_file.read().strip())
    except (FileNotFoundError, ValueError):
        return default


def write_timestamp(path, timestamp):
    with open(path, "w", encoding="utf-8") as timestamp_file:
        timestamp_file.write(str(timestamp))


def read_sequence_token(path):
    try:
        with open(path, encoding="utf-8") as token_file:
            return token_file.read().strip() or None
    except FileNotFoundError:
        return None


def write_sequence_token(path, token):
    if token:
        with open(path, "w", encoding="utf-8") as token_file:
            token_file.write(token)


def event_payload(level, event, message, now):
    elapsed_file = "/tmp/lvx-cw-elapsed-t0"
    previous_file = "/tmp/lvx-cw-prev-t0"
    if not os.path.exists(elapsed_file):
        write_timestamp(elapsed_file, now)
    elapsed_seconds = max(0, int(round(now - read_timestamp(elapsed_file, now))))
    payload = {
        "level": level,
        "event": event,
        "message": message,
        "elapsed_s": elapsed_seconds,
        "elapsed": format_duration(elapsed_seconds),
    }
    if os.path.exists(previous_file):
        duration_seconds = max(0, int(round(now - read_timestamp(previous_file, now))))
        payload["duration_s"] = duration_seconds
        payload["duration"] = format_duration(duration_seconds)
    write_timestamp(previous_file, now)
    return payload


def run_aws(command, timeout):
    kwargs = {"capture_output": True, "text": True}
    if timeout is not None:
        kwargs["timeout"] = timeout
    return subprocess.run(command, **kwargs)


def main():
    if len(sys.argv) != 4:
        raise SystemExit("usage: worker_cloudwatch_log.py LEVEL EVENT MESSAGE")

    level, event, message = sys.argv[1:4]
    log_group = os.environ.get("LVX_LOG_GROUP", "")
    log_stream = os.environ.get("LVX_LOG_STREAM", "")
    region = os.environ.get("LVX_REGION", "")
    if not log_group or not log_stream or not region:
        return 0

    attempts = max(1, int(os.environ.get("LVX_CW_ATTEMPTS", "3")))
    timeout_value = os.environ.get("LVX_CW_TIMEOUT_SECONDS", "").strip()
    timeout = int(timeout_value) if timeout_value else None
    token_path = "/tmp/lvx-cw-seq-" + log_stream.replace("/", "_")
    now = time.time()
    events = json.dumps([{
        "timestamp": int(now * 1000),
        "message": json.dumps(event_payload(level, event, message, now)),
    }])

    for _ in range(attempts):
        command = [
            "aws", "logs", "put-log-events",
            "--log-group-name", log_group,
            "--log-stream-name", log_stream,
            "--log-events", events,
            "--region", region,
        ]
        if timeout is not None:
            command += ["--cli-read-timeout", "5", "--cli-connect-timeout", "3"]
        sequence_token = read_sequence_token(token_path)
        if sequence_token:
            command += ["--sequence-token", sequence_token]
        result = run_aws(command, timeout)
        if result.returncode == 0:
            try:
                write_sequence_token(
                    token_path,
                    json.loads(result.stdout).get("nextSequenceToken"),
                )
            except (AttributeError, json.JSONDecodeError):
                pass
            return 0

        error = result.stderr or result.stdout or ""
        if "ResourceNotFoundException" in error:
            run_aws([
                "aws", "logs", "create-log-stream",
                "--log-group-name", log_group,
                "--log-stream-name", log_stream,
                "--region", region,
            ], timeout)
            continue
        match = re.search(r'"expectedSequenceToken":\s*"([^"]+)"', error)
        if match:
            write_sequence_token(token_path, match.group(1))
            continue
        print(error, file=sys.stderr)
        return 1
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
