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

// Package lvxauth implements the lvx-auth reverse-proxy sidecar that
// enforces Bearer API key authentication and per-key rate limits in front of
// an inference upstream. File mode loads local JSON fixtures; cloud mode
// loads S3 auth manifests and resolves tokens from Secrets Manager.
// Allowlists hot-reload on SIGHUP and on a configurable poll interval.
package lvxauth

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/scalingtelemetry"
)

// Config holds runtime settings for lvx-auth.
type Config struct {
	Listen       string
	Upstream     string
	ConfigPath   string
	HealthPath   string
	Region       string
	Bucket       string
	ServiceID    string
	PollInterval time.Duration // 0 disables polling
}

// ParseConfig builds Config from args and environment.
// Flags override env when explicitly set; env provides cloud defaults.
func ParseConfig(args []string) (Config, error) {
	fs := flag.NewFlagSet("lvx-auth", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	listen := fs.String("listen", envOr("LVX_LISTEN", ":8080"), "listen address")
	upstream := fs.String("upstream", envOr("LVX_UPSTREAM", "http://127.0.0.1:8000"), "upstream inference base URL")
	configPath := fs.String("config", os.Getenv("LVX_AUTH_CONFIG"), "path to local auth allowlist JSON (file mode)")
	healthPath := fs.String("health-path", envOr("LVX_HEALTH_PATH", "/health"), "unauthenticated health check path")
	region := fs.String("region", firstNonEmpty(os.Getenv("LVX_REGION"), os.Getenv("AWS_REGION")), "AWS region (cloud mode)")
	pollDefault := envOr("LVX_AUTH_POLL_INTERVAL", "30s")
	pollInterval := fs.String("poll-interval", pollDefault, "allowlist poll interval (0 disables; e.g. 30s)")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	poll, err := parsePollInterval(*pollInterval)
	if err != nil {
		return Config{}, fmt.Errorf("invalid --poll-interval: %w", err)
	}

	cfg := Config{
		Listen:       strings.TrimSpace(*listen),
		Upstream:     strings.TrimSpace(*upstream),
		ConfigPath:   strings.TrimSpace(*configPath),
		HealthPath:   normalizeHealthPath(*healthPath),
		Region:       strings.TrimSpace(*region),
		Bucket:       strings.TrimSpace(os.Getenv("LVX_BUCKET")),
		ServiceID:    strings.TrimSpace(os.Getenv("LVX_SERVICE_ID")),
		PollInterval: poll,
	}
	if cfg.Listen == "" {
		return Config{}, fmt.Errorf("--listen is required")
	}
	if cfg.Upstream == "" {
		return Config{}, fmt.Errorf("--upstream is required")
	}
	if cfg.ConfigPath == "" && (cfg.Bucket == "" || cfg.ServiceID == "") {
		return Config{}, fmt.Errorf("set --config for file mode, or LVX_BUCKET + LVX_SERVICE_ID for cloud mode")
	}
	if cfg.ConfigPath == "" && cfg.Region == "" {
		return Config{}, fmt.Errorf("--region (or LVX_REGION / AWS_REGION) is required for cloud mode")
	}
	if _, err := url.ParseRequestURI(cfg.Upstream); err != nil {
		return Config{}, fmt.Errorf("invalid --upstream %q: %w", cfg.Upstream, err)
	}
	return cfg, nil
}

func parsePollInterval(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "0" {
		return 0, nil
	}
	if d, err := time.ParseDuration(raw); err == nil {
		if d < 0 {
			return 0, fmt.Errorf("must be >= 0")
		}
		return d, nil
	}
	// Allow bare seconds as integer.
	sec, err := strconv.Atoi(raw)
	if err != nil {
		return 0, err
	}
	if sec < 0 {
		return 0, fmt.Errorf("must be >= 0")
	}
	return time.Duration(sec) * time.Second, nil
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func normalizeHealthPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "/health"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}

// Run parses args, loads the allowlist, and serves until the process exits.
func Run(args []string) error {
	cfg, err := ParseConfig(args)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := NewAllowlistStore(nil)
	var reloader *Reloader
	var source string

	if cfg.ConfigPath != "" {
		reloader = NewFileReloader(store, cfg.ConfigPath)
		source = cfg.ConfigPath
	} else {
		s3Client, secrets, clientErr := NewDefaultCloudClients(ctx, cfg.Region)
		if clientErr != nil {
			return clientErr
		}
		cloudCfg := CloudLoadConfig{
			Region:    cfg.Region,
			Bucket:    cfg.Bucket,
			ServiceID: cfg.ServiceID,
		}
		reloader = NewCloudReloader(store, cloudCfg, s3Client, secrets)
		source = fmt.Sprintf("s3://%s/%s", cfg.Bucket, defaults.ServiceAuthManifestKey(cfg.ServiceID))
	}

	if err := reloader.ForceReload(ctx); err != nil {
		return err
	}

	upstream, err := url.Parse(cfg.Upstream)
	if err != nil {
		return fmt.Errorf("parse upstream: %w", err)
	}
	// Usage events are JSON lines on stdout; operational logs stay on stderr.
	usage := NewUsageLog(os.Stdout, os.Stderr)
	defer usage.Close()

	runtimeEnv := LoadRuntimeEnv(cfg.ConfigPath == "")
	inFlight := &InFlight{}
	// The local-only endpoint is an experimental telemetry primitive. Failure
	// must not stop inference; a collector must treat it as missing data.
	if cfg.ConfigPath == "" {
		metricsServer, metricsErr := startInFlightMetrics(inFlight, store)
		if metricsErr != nil {
			fmt.Fprintf(os.Stderr, "lvx-auth: in-flight metrics unavailable: %v\n", metricsErr)
		} else {
			defer metricsServer.Close()
		}
		if enabled, ok := envBool("LVX_SCALING_TELEMETRY"); ok && enabled {
			telemetryConfig := scalingtelemetry.Config{
				ProjectID:      strings.TrimSpace(os.Getenv("LVX_PROJECT_ID")),
				ServiceID:      cfg.ServiceID,
				Bucket:         cfg.Bucket,
				TargetGroupARN: strings.TrimSpace(os.Getenv("LVX_TARGET_GROUP_ARN")),
			}
			go scalingtelemetry.RunCloud(ctx, cfg.Region, telemetryConfig, inFlight.CompletedMinute, os.Stderr)
		}
	}
	handler := NewHandler(HandlerOptions{
		Upstream:                  upstream,
		Store:                     store,
		HealthPath:                cfg.HealthPath,
		Limiter:                   NewRateLimiter(),
		Usage:                     usage,
		InFlight:                  inFlight,
		TrustProxy:                runtimeEnv.TrustProxy,
		PreAuthRateLimitPerMin:    runtimeEnv.PreAuthRateLimitPerMin,
		PublicIPRateLimitPerMin:   runtimeEnv.PublicIPRateLimitPerMin,
		FailedAuthRateLimitPerMin: runtimeEnv.FailedAuthRateLimitPerMin,
	})

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP)
	defer signal.Stop(signals)
	go watchReloadSignals(ctx, reloader, signals)
	if cfg.PollInterval > 0 {
		go pollReload(ctx, reloader, cfg.PollInterval)
	}

	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	addr := listener.Addr().String()
	fmt.Fprintf(os.Stderr, "lvx-auth listening on %s → %s (source %s; poll %s)\n",
		addr, cfg.Upstream, source, formatPoll(cfg.PollInterval))
	srv := newAuthHTTPServer(addr, handler)
	return srv.Serve(listener)
}

func formatPoll(d time.Duration) string {
	if d <= 0 {
		return "off"
	}
	return d.String()
}

func watchReloadSignals(ctx context.Context, reloader *Reloader, signals <-chan os.Signal) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-signals:
			if err := reloader.ForceReload(context.Background()); err != nil {
				fmt.Fprintf(os.Stderr, "lvx-auth: reload failed: %v\n", err)
				continue
			}
			fmt.Fprintf(os.Stderr, "lvx-auth: reloaded allowlist (SIGHUP) revision=%d\n", reloader.store.Revision())
		}
	}
}

func pollReload(ctx context.Context, reloader *Reloader, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			prev := reloader.store.Revision()
			if err := reloader.Reload(context.Background()); err != nil {
				fmt.Fprintf(os.Stderr, "lvx-auth: poll reload failed: %v\n", err)
				continue
			}
			if cur := reloader.store.Revision(); cur != prev {
				fmt.Fprintf(os.Stderr, "lvx-auth: reloaded allowlist (poll) revision=%d\n", cur)
			}
		}
	}
}
