import http.client
import http.server
import threading
import time
import unittest

import benchmark_loopback_proxy as probe


class ProbeTests(unittest.TestCase):
    def test_stream_count_and_unrelated_route(self):
        started = threading.Event()
        release = threading.Event()

        class Upstream(http.server.BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_POST(self):
                self.rfile.read(int(self.headers.get("Content-Length", "0")))
                self.send_response(200)
                self.end_headers()
                self.wfile.write(b"first\n")
                self.wfile.flush()
                started.set()
                release.wait(3)
                self.wfile.write(b"done\n")

        upstream = probe.Server(("127.0.0.1", 0), Upstream)
        proxy = probe.Server(("127.0.0.1", 0), probe.Proxy)
        old_port = probe.UPSTREAM_PORT
        probe.UPSTREAM_PORT = upstream.server_address[1]
        for server in (upstream, proxy):
            threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            conn = http.client.HTTPConnection("127.0.0.1", proxy.server_address[1], timeout=5)
            conn.request("POST", "/v1/chat/completions", body=b"{}")
            response = conn.getresponse()
            self.assertTrue(started.wait(3))
            self.assertEqual(response.readline(), b"first\n")
            self.assertEqual(probe.counter.get(), 1)
            release.set()
            self.assertEqual(response.read(), b"done\n")
            conn.close()
            deadline = time.monotonic() + 3
            while probe.counter.get() and time.monotonic() < deadline:
                time.sleep(0.01)
            self.assertEqual(probe.counter.get(), 0)
        finally:
            release.set()
            proxy.shutdown()
            upstream.shutdown()
            proxy.server_close()
            upstream.server_close()
            probe.UPSTREAM_PORT = old_port

    def test_metrics_does_not_disclose_other_data(self):
        server = probe.Server(("127.0.0.1", 0), probe.Metrics)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            conn = http.client.HTTPConnection("127.0.0.1", server.server_address[1], timeout=5)
            conn.request("GET", "/metrics")
            response = conn.getresponse()
            self.assertEqual(response.status, 200)
            self.assertEqual(response.read(), b'{"chat_requests_in_flight": 0}')
            conn.close()
        finally:
            server.shutdown()
            server.server_close()


if __name__ == "__main__":
    unittest.main()
