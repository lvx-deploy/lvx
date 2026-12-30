import contextlib
import io
import json
import os
import sys
import unittest
from unittest.mock import patch

from . import qualification_waf_probe as probe


class WAFProbeTests(unittest.TestCase):
    def test_payload_boundaries_are_valid_json(self):
        for size in (8191, 8192, 8193):
            body = probe.payload("test-model", size)
            self.assertEqual(len(body), size)
            self.assertEqual(json.loads(body)["model"], "test-model")

    def test_response_shapes(self):
        self.assertTrue(probe.valid_response(b'{"object":"chat.completion","choices":[{}]}', False))
        self.assertFalse(probe.valid_response(b'{"object":"chat.completion","choices":[]}', False))
        self.assertTrue(probe.valid_response(b'data: {"object": "chat.completion.chunk", "choices": [{"delta": {"content": "x"}, "finish_reason": "stop"}]}\n\ndata: [DONE]\n', True))
        self.assertFalse(probe.valid_response(b'data: [DONE]\n', True))

    def test_count_probes_cover_routes_and_hide_secrets(self):
        calls = []
        def fake_request(endpoint, path, method, body, key, user_agent):
            calls.append((path, method, len(body), bool(key), user_agent))
            if not key:
                return 401, b''
            if not user_agent or path != '/v1/chat/completions' or method != 'POST':
                return 403, b''
            if json.loads(body)['stream']:
                return 200, b'data: {"object":"chat.completion.chunk","choices":[{"delta":{"content":"x"},"finish_reason":"stop"}]}\n\ndata: [DONE]\n'
            return 200, b'{"object":"chat.completion","choices":[{}]}'
        env = {"LVX_WAF_TEST_ENDPOINT": "http://example.com", "LVX_WAF_TEST_MODEL": "model", "LVX_WAF_TEST_KEY": "secret-value"}
        output = io.StringIO()
        with patch.dict(os.environ, env, clear=True), patch.object(sys, 'argv', ['probe', 'count']), patch.object(probe, 'request', fake_request), contextlib.redirect_stdout(output):
            self.assertEqual(probe.main(), 0)
        self.assertNotIn('secret-value', output.getvalue())
        self.assertIn(('/v1/chat/completions', 'POST', 8193, True, True), calls)
        self.assertIn(('/team/v1/chat/completions', 'POST', 8193, True, True), calls)
        self.assertIn(('/v1/chat/completions', 'PUT', 8193, True, True), calls)

    def test_strict_accepts_observed_boundary_but_checks_larger_body(self):
        def fake_request(endpoint, path, method, body, key, user_agent):
            if len(body) >= 8192:
                return 403, b''
            return 200, b'{"object":"chat.completion","choices":[{}]}'
        env = {"LVX_WAF_TEST_ENDPOINT": "http://example.com", "LVX_WAF_TEST_MODEL": "model", "LVX_WAF_TEST_KEY": "secret"}
        with patch.dict(os.environ, env, clear=True), patch.object(sys, 'argv', ['probe', 'strict']), patch.object(probe, 'request', fake_request), contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(probe.main(), 0)


if __name__ == '__main__':
    unittest.main()
