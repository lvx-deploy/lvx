import unittest

import analyze_autoscaling_benchmark as analysis


class AnalysisTests(unittest.TestCase):
    def test_aligns_samples_and_does_not_turn_missing_into_zero(self):
        requests = [{"started_at": "2026-11-17T08:00:00+00:00", "outcome": "ok", "status": 200, "duration_ms": 10}]
        samples = [
            {"timestamp": "2026-11-17T07:59:59+00:00", "status": "ok", "proxy": {"status": "ok", "chat_requests_in_flight": 8}, "metrics": {"vllm:num_requests_waiting": [8], "vllm:num_requests_running": [8]}},
            {"timestamp": "2026-11-17T08:00:10+00:00", "status": "ok", "proxy": {"status": "ok", "chat_requests_in_flight": 2}, "metrics": {"vllm:num_requests_waiting": [0], "vllm:num_requests_running": [1]}},
            {"timestamp": "2026-11-17T08:00:20+00:00", "status": "error", "proxy": {"status": "error"}},
            {"timestamp": "2026-11-17T08:01:00+00:00", "status": "ok", "proxy": {"status": "ok", "chat_requests_in_flight": 9}, "metrics": {"vllm:num_requests_waiting": [9], "vllm:num_requests_running": [9]}},
        ]
        result = analysis.summarize(requests, [samples], 60)
        self.assertEqual(result["instances"][0]["samples"], 2)
        self.assertEqual(result["instances"][0]["valid_samples"], 1)
        self.assertEqual(result["instances"][0]["mean_in_flight"], 2)
        self.assertEqual(result["instances"][0]["mean_waiting"], 0)

    def test_percentile_uses_nearest_rank(self):
        self.assertEqual(analysis.percentile(list(range(1, 21)), 0.95), 19)
        self.assertIsNone(analysis.percentile([], 0.95))


if __name__ == "__main__":
    unittest.main()
