#!/usr/bin/env python3
"""Run bounded WAF chat probes against an explicitly selected disposable endpoint.

The endpoint, model and bearer token are passed in environment variables. Output
contains only probe names, status codes and assertion results. WAF metrics remain
necessary to attribute 403 responses to the expected rule.
"""

import argparse
import http.client
import json
import os
import sys
from urllib.parse import urlsplit

MAX_RESPONSE = 1024 * 1024


def payload(model, size=None, stream=False, long_prompt=False):
    text = "Summarize the following text: " + ("A quiet garden grows beside the river. " * 300 if long_prompt else "Say hello.")
    body = json.dumps({"model": model, "messages": [{"role": "user", "content": text}],
                       "max_tokens": 16, "temperature": 0, "stream": stream},
                      separators=(",", ":")).encode("utf-8")
    if size is not None:
        if len(body) > size:
            raise ValueError("base payload exceeds requested size")
        body += b" " * (size - len(body))
    return body


def request(endpoint, path, method, body, token, user_agent=True):
    url = urlsplit(endpoint)
    if url.scheme not in ("http", "https") or not url.hostname or url.username or url.password or url.query or url.fragment or url.path not in ("", "/"):
        raise ValueError("endpoint must be an HTTP(S) origin without credentials or path")
    cls = http.client.HTTPSConnection if url.scheme == "https" else http.client.HTTPConnection
    connection = cls(url.hostname, url.port, timeout=120)
    headers = {"Content-Type": "application/json", "Accept": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    if user_agent:
        headers["User-Agent"] = "lvx-qualification-waf-probe/1"
    try:
        connection.request(method, path, body=body, headers=headers)
        response = connection.getresponse()
        result = response.read(MAX_RESPONSE + 1)
        if len(result) > MAX_RESPONSE:
            raise ValueError("response exceeds limit")
        return response.status, result
    finally:
        connection.close()


def valid_response(body, stream):
    if not stream:
        try:
            value = json.loads(body)
            return isinstance(value, dict) and value.get("object") == "chat.completion" and bool(value.get("choices"))
        except (ValueError, UnicodeError):
            return False
    try:
        done = False
        content = False
        finish = False
        for line in body.decode("utf-8").splitlines():
            if not line.startswith("data:"):
                continue
            data = line[5:].strip()
            if data == "[DONE]":
                done = True
            else:
                value = json.loads(data)
                if not isinstance(value, dict) or value.get("object") != "chat.completion.chunk" or done:
                    return False
                for choice in value.get("choices", []):
                    content |= bool(choice.get("delta", {}).get("content"))
                    finish |= choice.get("finish_reason") in ("stop", "length")
        return done and content and finish
    except (UnicodeError, ValueError, TypeError, AttributeError):
        return False


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("phase", choices=("strict", "count", "rollback"))
    args = parser.parse_args()
    endpoint = os.environ.get("LVX_WAF_TEST_ENDPOINT", "")
    model = os.environ.get("LVX_WAF_TEST_MODEL", "")
    token = os.environ.get("LVX_WAF_TEST_KEY", "")
    if not endpoint or not model or not token:
        parser.error("set LVX_WAF_TEST_ENDPOINT, LVX_WAF_TEST_MODEL and LVX_WAF_TEST_KEY privately")
    chat = "/v1/chat/completions"
    tests = []
    for size in (8191, 8192, 8193):
        if args.phase == "count" or size == 8191:
            expected = (200,)
        elif size == 8192:
            # AWS documents an 8 KiB threshold; a live ALB returned 403 at the
            # exact boundary. Attribute any 403 to the size rule separately.
            expected = (200, 403)
        else:
            expected = (403,)
        tests.append((f"chat_{size}", chat, "POST", payload(model, size), token, True, expected, False))
    if args.phase == "count":
        tests.extend([
            ("chat_long", chat, "POST", payload(model, long_prompt=True), token, True, (200,), False),
            ("chat_long_stream", chat, "POST", payload(model, stream=True, long_prompt=True), token, True, (200,), True),
            ("oversize_other_path", "/other", "POST", payload(model, 8193), token, True, (403,), False),
            ("oversize_prefixed", "/team" + chat, "POST", payload(model, 8193), token, True, (403,), False),
            ("oversize_suffix", chat + "/extra", "POST", payload(model, 8193), token, True, (403,), False),
            ("oversize_other_method", chat, "PUT", payload(model, 8193), token, True, (403,), False),
            ("missing_auth", chat, "POST", payload(model, 8193), "", True, (401,), False),
            ("missing_user_agent", chat, "POST", payload(model), token, False, (403,), False),
        ])
    failures = 0
    for name, path, method, body, key, user_agent, expected, stream in tests:
        try:
            status, response = request(endpoint, path, method, body, key, user_agent)
            passed = status in expected and (status != 200 or valid_response(response, stream))
            print(json.dumps({"probe": name, "status": status, "expected": list(expected), "pass": passed}))
        except (OSError, ValueError, http.client.HTTPException):
            passed = False
            print(json.dumps({"probe": name, "error": "request_or_response_error", "pass": False}))
        failures += not passed
    if args.phase == "count":
        print(json.dumps({"probe": "waf_rule_attribution", "status": "requires_independent_metrics"}))
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
