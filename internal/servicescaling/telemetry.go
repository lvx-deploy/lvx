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

package servicescaling

import (
	"fmt"
	"math"
	"time"
)

// HealthyTargets is a timestamped, authoritative snapshot of the instances
// eligible to serve the service. An empty set cannot produce a scaling value.
type HealthyTargets struct {
	InstanceIDs []string
	ObservedAt  time.Time
}

// InFlightObservation is one instance's time-weighted admitted chat-request
// mean. A zero is valid only when an actual fresh observation was received.
type InFlightObservation struct {
	Count      float64
	ObservedAt time.Time
}

// HealthyInFlightAverage calculates a fleet value only with complete, fresh
// coverage of a fresh healthy-target snapshot. Extra non-healthy observations
// do not contribute. This function does not discover targets, publish metrics,
// or decide whether an observed count is an appropriate scaling signal.
func HealthyInFlightAverage(targets HealthyTargets, observations map[string]InFlightObservation, now time.Time, maxAge time.Duration) (float64, error) {
	if now.IsZero() || maxAge <= 0 {
		return 0, fmt.Errorf("valid current time and positive freshness limit are required")
	}
	if !telemetryFresh(targets.ObservedAt, now, maxAge) {
		return 0, fmt.Errorf("healthy-target snapshot is missing, stale, or from the future")
	}
	if len(targets.InstanceIDs) == 0 {
		return 0, fmt.Errorf("no healthy targets")
	}
	seen := make(map[string]struct{}, len(targets.InstanceIDs))
	total := float64(0)
	for _, id := range targets.InstanceIDs {
		if id == "" {
			return 0, fmt.Errorf("healthy target has no instance ID")
		}
		if _, exists := seen[id]; exists {
			return 0, fmt.Errorf("duplicate healthy target %q", id)
		}
		seen[id] = struct{}{}
		observation, exists := observations[id]
		if !exists || observation.Count < 0 || math.IsNaN(observation.Count) || math.IsInf(observation.Count, 0) || !telemetryFresh(observation.ObservedAt, now, maxAge) {
			return 0, fmt.Errorf("healthy target %q has a missing, invalid, or stale observation", id)
		}
		total += float64(observation.Count)
	}
	return total / float64(len(seen)), nil
}

func telemetryFresh(observedAt, now time.Time, maxAge time.Duration) bool {
	return !observedAt.IsZero() && !observedAt.After(now) && now.Sub(observedAt) <= maxAge
}
