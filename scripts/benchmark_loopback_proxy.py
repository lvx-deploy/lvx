#!/usr/bin/env python3
"""Temporary loopback-only chat concurrency probe for a disposable service.

This benchmark aid adds an HTTP hop; it is not production instrumentation.
It handles fixed-length requests and streams responses until EOF. The separate
metrics listener exposes only a counter. Stop traffic before stopping it.
"""

import http.client
import http.server
import json
import socketserver
import threading


class Counter:
    def __init__(self):
        self.lock = threading.Lock()
        self.value = 0

    def add(self, value):
        with self.lock:
            self.value += value

    def get(self):
        with self.lock:
            return self.value


counter = Counter()
UPSTREAM_PORT = 8000
HOP = {"connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "te", "trailer", "transfer-encoding", "upgrade", "content-length"}


class QuietHandler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass


class Proxy(QuietHandler):
    # HTTP/1.0 deliberately delimits responses by closing the connection.
    protocol_version = "HTTP/1.0"

    def forward(self):
        if self.headers.get("Transfer-Encoding"):
            self.send_error(411)
            return
        try:
            size = int(self.headers.get("Content-Length", "0"))
            if not 0 <= size <= 32 * 1024 * 1024:
                self.send_error(413)
                return
        except ValueError:
            self.send_error(400)
            return
        body = self.rfile.read(size) if size else None
        counted = self.command == "POST" and self.path.split("?", 1)[0] == "/v1/chat/completions"
        if counted:
            counter.add(1)
        upstream = http.client.HTTPConnection("127.0.0.1", UPSTREAM_PORT, timeout=600)
        sent_headers = False
        try:
            headers = {k: v for k, v in self.headers.items() if k.lower() not in HOP}
            upstream.request(self.command, self.path, body=body, headers=headers)
            response = upstream.getresponse()
            self.send_response_only(response.status)
            for name, value in response.getheaders():
                if name.lower() not in HOP:
                    self.send_header(name, value)
            self.send_header("Connection", "close")
            self.end_headers()
            sent_headers = True
            while True:
                chunk = response.read1(65536)
                if not chunk:
                    break
                self.wfile.write(chunk)
                self.wfile.flush()
        except (OSError, http.client.HTTPException):
            if not sent_headers:
                try:
                    self.send_error(502)
                except OSError:
                    pass
        finally:
            upstream.close()
            if counted:
                counter.add(-1)
            self.close_connection = True

    do_GET = forward
    do_POST = forward


class Metrics(QuietHandler):
    def do_GET(self):
        if self.path != "/metrics":
            self.send_error(404)
            return
        body = json.dumps({"chat_requests_in_flight": counter.get()}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


class Server(socketserver.ThreadingMixIn, http.server.HTTPServer):
    daemon_threads = True
    allow_reuse_address = True


def main():
    proxy = Server(("127.0.0.1", 18000), Proxy)
    metrics = Server(("127.0.0.1", 18001), Metrics)
    threading.Thread(target=metrics.serve_forever, daemon=True).start()
    try:
        proxy.serve_forever()
    finally:
        proxy.server_close()
        metrics.shutdown()
        metrics.server_close()


if __name__ == "__main__":
    main()
