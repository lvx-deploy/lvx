import unittest
from unittest import mock

import benchmark_vllm_metrics as sampler


class MetricsTests(unittest.TestCase):
    def test_parse_selected_series_without_retaining_labels(self):
        metrics = sampler.parse_metrics('''# HELP vllm:num_requests_running Running
vllm:num_requests_running{model_name="private-model",engine="0"} 2
vllm:num_requests_running{model_name="private-model",engine="1"} 3
vllm:num_requests_waiting{engine="0"} 0
vllm:kv_cache_usage_perc{engine="0"} 0.25
other_metric{secret="do-not-copy"} 100
''')
        self.assertEqual(metrics["vllm:num_requests_running"], [2, 3])
        self.assertEqual(metrics["vllm:num_requests_waiting"], [0])
        self.assertEqual(metrics["vllm:kv_cache_usage_perc"], [0.25])
        self.assertNotIn("private-model", repr(metrics))
        self.assertEqual(len(metrics), 3)

    def test_invalid_values_are_missing_not_zero(self):
        metrics = sampler.parse_metrics('''vllm:num_requests_running NaN
vllm:num_requests_running -1
vllm:num_requests_waiting garbage
''')
        self.assertEqual(metrics["vllm:num_requests_running"], [])
        self.assertEqual(metrics["vllm:num_requests_waiting"], [])

    def test_unavailable_endpoint_is_error(self):
        with mock.patch.object(sampler.urllib.request, "build_opener") as factory:
            factory.return_value.open.side_effect = OSError("private detail")
            self.assertEqual(sampler.collect(1), {"status": "error", "reason": "scrape_failed"})

    def test_proxy_gauge_and_invalid_values(self):
        with mock.patch.object(sampler.urllib.request, "build_opener") as factory:
            response = factory.return_value.open.return_value.__enter__.return_value
            response.read.return_value = b'{"chat_requests_in_flight":0}'
            self.assertEqual(sampler.collect_proxy(1, 18001), {"status": "ok", "chat_requests_in_flight": 0})
            response.read.return_value = b'{"chat_requests_in_flight":true}'
            self.assertEqual(sampler.collect_proxy(1, 18001), {"status": "error", "reason": "proxy_scrape_failed"})


if __name__ == "__main__":
    unittest.main()
