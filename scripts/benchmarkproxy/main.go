// Copyright 2026 Lucas Verdante
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// benchmarkproxy is a temporary, loopback-only measurement aid for disposable
// benchmark instances. It is not a production scaling metric publisher.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"
)

type counter struct{ active atomic.Int64 }

func (c *counter) proxy(upstream *url.URL) http.Handler {
	p := httputil.NewSingleHostReverseProxy(upstream)
	// Do not log URLs or request details on upstream failure.
	p.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions" {
			c.active.Add(1)
			defer c.active.Add(-1)
		}
		p.ServeHTTP(w, r)
	})
}

func (c *counter) metrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.URL.Path != "/metrics" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		InFlight int64 `json:"chat_requests_in_flight"`
	}{c.active.Load()})
}

func run() error {
	proxyPort := flag.Int("proxy-port", 18000, "loopback proxy port")
	metricsPort := flag.Int("metrics-port", 18001, "loopback metrics port")
	flag.Parse()
	if *proxyPort < 1 || *proxyPort > 65535 || *metricsPort < 1 || *metricsPort > 65535 || *proxyPort == *metricsPort {
		return errors.New("proxy and metrics ports must be distinct valid TCP ports")
	}
	proxyListener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *proxyPort))
	if err != nil {
		return fmt.Errorf("listen for proxy: %w", err)
	}
	defer proxyListener.Close()
	metricsListener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *metricsPort))
	if err != nil {
		return fmt.Errorf("listen for metrics: %w", err)
	}
	defer metricsListener.Close()
	upstream, _ := url.Parse("http://127.0.0.1:8000")
	c := &counter{}
	proxyServer := &http.Server{Handler: c.proxy(upstream), ReadHeaderTimeout: 10 * time.Second}
	metricsServer := &http.Server{Handler: http.HandlerFunc(c.metrics), ReadHeaderTimeout: 10 * time.Second}
	errs := make(chan error, 2)
	go func() { errs <- proxyServer.Serve(proxyListener) }()
	go func() { errs <- metricsServer.Serve(metricsListener) }()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
		// Benchmark cleanup must stop traffic before terminating the proxy.
		_ = proxyServer.Close()
		_ = metricsServer.Close()
		return nil
	}
}

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
