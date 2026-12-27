import asyncio
import contextlib
import io
import json
import os
import types
import unittest
from unittest import mock

from aiohttp import web

import benchmark_chat_load as bench


class LoadTests(unittest.IsolatedAsyncioTestCase):
    async def test_streaming_and_nonstreaming_with_authenticated_server(self):
        received = []

        async def handler(request):
            received.append(request.headers.get("Authorization"))
            body = await request.json()
            if not body["stream"]:
                return web.json_response({"private": "response content", "usage": {"prompt_tokens": 8, "completion_tokens": 3}})
            response = web.StreamResponse(headers={"Content-Type": "text/event-stream"})
            await response.prepare(request)
            await response.write(b'data: {"choices":[{"delta":{"content":"private"}}]}\n\n')
            await response.write(b'data: {"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":3}}\n\n')
            await response.write(b'data: [DONE]\n\n')
            await response.write_eof()
            return response

        app = web.Application()
        app.router.add_post("/v1/chat/completions", handler)
        runner = web.AppRunner(app)
        await runner.setup()
        self.addAsyncCleanup(runner.cleanup)
        site = web.TCPSite(runner, "127.0.0.1", 0)
        await site.start()
        port = site._server.sockets[0].getsockname()[1]
        args = types.SimpleNamespace(endpoint=f"http://127.0.0.1:{port}/v1/chat/completions", model="m",
                                     duration=0.1, rate=20, workload="mixed", max_tokens=5,
                                     min_tokens=0, prompt_repetitions=1, mixed_long_multiplier=4, max_in_flight=4, timeout=2, max_schedule_lag=1)
        out = io.StringIO()
        with mock.patch.dict(os.environ, {"OPENAI_API_KEY": "secret-test-key"}), contextlib.redirect_stdout(out):
            await bench.run(args)
        results = [json.loads(line) for line in out.getvalue().splitlines()]
        self.assertEqual(len(results), 2)
        self.assertEqual([r["outcome"] for r in results], ["ok", "ok"])
        self.assertEqual([r["stream"] for r in results], [False, True])
        self.assertIn("first_content_ms", results[1])
        self.assertEqual(results[0]["tokens"]["completion_tokens"], 3)
        self.assertEqual(results[1]["tokens"]["prompt_tokens"], 8)
        self.assertEqual(received, ["Bearer secret-test-key", "Bearer secret-test-key"])
        self.assertNotIn("secret-test-key", out.getvalue())
        self.assertNotIn("private", out.getvalue())

    def test_content_chunk_excludes_metadata_and_invalid_data(self):
        self.assertFalse(bench.content_chunk('{"choices":[{"delta":{"role":"assistant"}}]}'))
        self.assertFalse(bench.content_chunk("[DONE]"))
        self.assertTrue(bench.content_chunk('{"choices":[{"delta":{"content":"x"}}]}'))


if __name__ == "__main__":
    unittest.main()
