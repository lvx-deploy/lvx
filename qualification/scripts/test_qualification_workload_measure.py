#!/usr/bin/env python3
import asyncio
import unittest
from unittest import mock

from . import qualification_workload_measure as measure


class FakeTokenizer:
    def apply_chat_template(self, messages, **kwargs):
        if (not kwargs.get("add_generation_prompt") or kwargs.get("enable_thinking") is not False
                or kwargs.get("return_dict") is not False):
            raise AssertionError("unexpected template arguments")
        return list(range(len(messages[0]["content"].split()) + 8))


class FakeContent:
    def __init__(self, chunks):
        self.chunks = chunks
    def __aiter__(self):
        async def iterator():
            for chunk in self.chunks:
                yield chunk
        return iterator()


class FakeResponse:
    def __init__(self, chunks, status=200):
        self.status = status
        self.content = FakeContent(chunks)
    async def __aenter__(self):
        return self
    async def __aexit__(self, *args):
        return None


class FakeSession:
    def __init__(self, response):
        self.response = response
    def post(self, *args, **kwargs):
        if kwargs.get("allow_redirects") is not False:
            raise AssertionError("credentials must not follow redirects")
        self.body = kwargs.get("json")
        return self.response


class MeasurementTests(unittest.IsolatedAsyncioTestCase):
    async def test_selected_cell_preserves_sequence_and_traffic(self):
        with mock.patch.dict("os.environ", {"OPENAI_API_KEY": "fixture"}), \
                mock.patch.object(measure, "run_cell", new_callable=mock.AsyncMock) as run:
            run.return_value = {"successes": 30}
            result = await measure.run("http://example.invalid", "fixture", FakeTokenizer(), False, 3)
            self.assertEqual(result, [{"successes": 30}])
            run.assert_awaited_once()
            self.assertEqual(run.await_args.args[4:], (4096, 1, 3000, False))

    def test_ministral_requires_mistral_tokenizer_backend(self):
        with self.assertRaises(ValueError):
            measure.validate_tokenizer_backend("mistral-common", FakeTokenizer())
        mistral = type("MistralCommonBackend", (), {})()
        measure.validate_tokenizer_backend("mistral-common", mistral)
        with self.assertRaises(ValueError):
            measure.validate_tokenizer_backend("transformers", mistral)
        measure.validate_tokenizer_backend("transformers", FakeTokenizer())

    def test_prompts_use_template_token_counts_and_vary_prefix(self):
        tokenizer = FakeTokenizer()
        prompt, count = measure.prompt_for(tokenizer, 512, 1)
        other, other_count = measure.prompt_for(tokenizer, 512, 2)
        self.assertLessEqual(abs(count - 512), 32)
        self.assertLessEqual(abs(other_count - 512), 32)
        self.assertNotEqual(prompt[:20], other[:20])

    async def test_stream_requires_usage_and_does_not_return_content(self):
        chunks = [b'data: {"choices":[{"delta":{"content":"private-content"},"finish_reason":null}]}\n',
                  b'data: {"choices":[{"delta":{},"finish_reason":"stop"}]}\n',
                  b'data: {"choices":[],"usage":{"prompt_tokens":512,"completion_tokens":1}}\n',
                  b'data: [DONE]\n']
        result = await measure.request(FakeSession(FakeResponse(chunks)), "http://example.invalid", "model", "private-prompt", 512)
        self.assertEqual(result["outcome"], "ok")
        self.assertEqual(result["completion_tokens"], 1)
        self.assertNotIn("private", str(result))
        mismatch = await measure.request(FakeSession(FakeResponse(chunks)), "http://example.invalid", "model", "private-prompt", 513)
        self.assertEqual(mismatch["outcome"], "tokenizer_mismatch")
        incomplete = await measure.request(FakeSession(FakeResponse(chunks[:2])), "http://example.invalid", "model", "private-prompt", 512)
        self.assertEqual(incomplete["outcome"], "incomplete_stream")

    async def test_standard_chat_does_not_send_qwen_thinking_controls(self):
        session = FakeSession(FakeResponse([], status=400))
        await measure.request(session, "http://example.invalid", "model", "private-prompt", 5, False)
        self.assertNotIn("chat_template_kwargs", session.body)
        await measure.request(session, "http://example.invalid", "model", "private-prompt", 5, True)
        self.assertEqual(session.body["chat_template_kwargs"], {"enable_thinking": False})

    def test_aggregate_reports_failures_and_no_raw_content(self):
        success = {"outcome": "ok", "first_content_ms": 10, "duration_ms": 20, "chunk_gaps_ms": [2],
                   "prompt_tokens": 512, "completion_tokens": 10, "finish_reason": "stop"}
        result = measure.summarize([success] * 29 + [{"outcome": "http_error", "status": 429}], 10, 512, 4)
        self.assertEqual(result["successes"], 29)
        self.assertEqual(result["failures"], {"http_error": 1})
        self.assertEqual(result["output_tokens_per_second"], 29.0)
        self.assertEqual(result["early_eos"], 29)
        self.assertEqual(result["ttft_ms"]["p95"], 10)

    async def test_warmup_failure_records_only_safe_category(self):
        with mock.patch.object(measure, "prompt_for", return_value=("private", 512)), \
             mock.patch.object(measure, "request", return_value={"outcome": "tokenizer_mismatch"}):
            with self.assertRaises(measure.MeasurementStageError) as caught:
                await measure.run_cell(None, "endpoint", "model", None, 512, 1, 0)
        self.assertEqual(caught.exception.category, "warmup_tokenizer_mismatch")
        self.assertNotIn("private", str(caught.exception))

    async def test_prompt_failure_hides_exception_details(self):
        with mock.patch.object(measure, "prompt_for", side_effect=ValueError("private input")):
            with self.assertRaises(measure.MeasurementStageError) as caught:
                await measure.run_cell(None, "endpoint", "model", None, 512, 1, 0)
        self.assertEqual(caught.exception.category, "prompt_construction_failure")
        self.assertNotIn("private", str(caught.exception))

    async def test_cell_timeout_counts_and_cancels_inflight_requests(self):
        started = 0
        cancelled = 0

        async def fake_request(*args):
            nonlocal started, cancelled
            started += 1
            if started <= measure.WARMUP:
                return {"outcome": "ok"}
            try:
                await asyncio.sleep(10)
            except asyncio.CancelledError:
                cancelled += 1
                raise

        with mock.patch.object(measure, "CELL_TIMEOUT", 0.03), \
             mock.patch.object(measure, "prompt_for", return_value=("private", 512)), \
             mock.patch.object(measure, "request", side_effect=fake_request):
            result = await measure.run_cell(None, "endpoint", "model", None, 512, 4, 0)
        self.assertEqual(result["requests"], measure.SAMPLES)
        self.assertEqual(result["failures"], {"cancelled_cell_timeout": measure.SAMPLES})
        self.assertEqual(cancelled, 4)


if __name__ == "__main__":
    unittest.main()
