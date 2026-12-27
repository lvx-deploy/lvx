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

package deploy

import (
	"fmt"
	"lvx-deploy/internal/deploy/deployment"
	"time"
)

// Early-fail thresholds for bootstrap watch. Tests may override.
var (
	serviceBootstrapUnusedFailAfter = 5 * time.Minute
	// FailedHealthChecks alone cannot distinguish a broken boot from a healthy
	// inference process that is still hydrating snapshot-backed weights or
	// compiling kernels. Give the first instance the full bootstrap budget;
	// /health is answered by lvx-auth only after inference is ready.
	serviceBootstrapFailedHealthFailAfter = serviceBootstrapWatchTimeout
	// After ASG has replaced at least once, abort sooner on continued FailedHealthChecks.
	serviceBootstrapReplacementFailedHealthFailAfter = 5 * time.Minute
)

// bootstrapWatchTracker accumulates target-health observations during
// watchServiceBootstrap and detects hopeless states that should abort early.
type bootstrapWatchTracker struct {
	startedAt time.Time
	now       func() time.Time

	// Per-service consecutive duration where every registered target is unused.
	unusedSince map[string]time.Time
	// Per-service consecutive duration with FailedHealthChecks and no healthy targets.
	failedHealthSince map[string]time.Time
	// Distinct instance IDs observed for each service across the watch.
	instanceIDs map[string]map[string]struct{}
}

func newBootstrapWatchTracker(now func() time.Time) *bootstrapWatchTracker {
	if now == nil {
		now = time.Now
	}
	t0 := now()
	return &bootstrapWatchTracker{
		startedAt:         t0,
		now:               now,
		unusedSince:       make(map[string]time.Time),
		failedHealthSince: make(map[string]time.Time),
		instanceIDs:       make(map[string]map[string]struct{}),
	}
}

func (t *bootstrapWatchTracker) clearStreaks(key string) {
	delete(t.unusedSince, key)
	delete(t.failedHealthSince, key)
}

// observe updates tracker state from the latest poll. Returns a non-nil error
// when bootstrap should abort early.
func (t *bootstrapWatchTracker) observe(statuses []deployment.ServiceBootstrapStatus) error {
	now := t.now()

	for _, st := range statuses {
		key := st.ServiceID
		if key == "" {
			key = st.ServiceName
		}
		name := st.ServiceName
		if name == "" {
			name = key
		}

		if st.Healthy > 0 || st.Ready {
			t.clearStreaks(key)
			continue
		}

		if _, ok := t.instanceIDs[key]; !ok {
			t.instanceIDs[key] = make(map[string]struct{})
		}
		for _, id := range st.InstanceIDs {
			if id == "" || id == "unknown" {
				continue
			}
			t.instanceIDs[key][id] = struct{}{}
		}
		seen := len(t.instanceIDs[key])

		// Unused wiring: all registered targets unused for a sustained streak.
		allUnused := st.Total > 0 && st.UnusedCount == st.Total
		if allUnused {
			delete(t.failedHealthSince, key)
			if _, ok := t.unusedSince[key]; !ok {
				t.unusedSince[key] = now
			}
			if now.Sub(t.unusedSince[key]) >= serviceBootstrapUnusedFailAfter {
				return fmt.Errorf(
					"service startup aborted: load balancer not routing to %s (Instance.NotInUse) after %s: %d/%d instances healthy (%s)",
					name,
					serviceBootstrapUnusedFailAfter,
					st.Healthy,
					st.Total,
					st.Summary,
				)
			}
			continue
		}
		delete(t.unusedSince, key)

		// Failed health checks (sidecar down, inference never ready, etc.).
		failedHealth := st.UnhealthyFailedChecks > 0 && st.Healthy == 0
		if !failedHealth {
			delete(t.failedHealthSince, key)
			continue
		}
		if _, ok := t.failedHealthSince[key]; !ok {
			t.failedHealthSince[key] = now
		}
		failedFor := now.Sub(t.failedHealthSince[key])

		if seen >= 2 && failedFor >= serviceBootstrapReplacementFailedHealthFailAfter {
			return fmt.Errorf(
				"service startup aborted: instance replaced without becoming healthy (saw %d instances for %s): %d/%d instances healthy (%s)",
				seen,
				name,
				st.Healthy,
				st.Total,
				st.Summary,
			)
		}
		if failedFor >= serviceBootstrapFailedHealthFailAfter {
			return fmt.Errorf(
				"service startup aborted: instances failing health checks for %s after %s without becoming healthy: %d/%d instances healthy (%s)",
				name,
				serviceBootstrapFailedHealthFailAfter,
				st.Healthy,
				st.Total,
				st.Summary,
			)
		}
	}
	return nil
}
