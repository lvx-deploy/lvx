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
	"context"
	"fmt"
	"time"
)

// HealthyTargetSource returns the current service target membership. Its
// timestamps must describe when membership was observed, not when it is read
// from a cache of unknown age.
type HealthyTargetSource interface {
	HealthyTargets(context.Context) (HealthyTargets, error)
}

// InFlightSource reads an instance's completed-window chat-request mean.
type InFlightSource interface {
	InFlight(context.Context, string) (InFlightObservation, error)
}

// InFlightPublisher publishes an aggregate service-level observation.
type InFlightPublisher interface {
	PublishInFlight(context.Context, time.Time, float64) error
}

// FleetTelemetryCollector implements the fail-closed collection contract.
// Concrete target discovery, transport, publication, and scheduling are supplied
// separately. Creating this type does not enable autoscaling.
type FleetTelemetryCollector struct {
	Targets      HealthyTargetSource
	Observations InFlightSource
	Publisher    InFlightPublisher
	Now          func() time.Time
	MaxAge       time.Duration
}

// CollectAndPublish rechecks membership after reading all targets and publishes
// only if both snapshots agree and all observations are fresh and complete.
// Membership can still change after the second check; callers must choose an
// appropriate freshness bound and handle missing subsequent periods.
func (c FleetTelemetryCollector) CollectAndPublish(ctx context.Context) error {
	if c.Targets == nil || c.Observations == nil || c.Publisher == nil || c.Now == nil || c.MaxAge <= 0 {
		return fmt.Errorf("fleet telemetry collector is not fully configured")
	}
	before, err := c.Targets.HealthyTargets(ctx)
	if err != nil {
		return fmt.Errorf("discover healthy targets: %w", err)
	}
	if !telemetryFresh(before.ObservedAt, c.Now(), c.MaxAge) {
		return fmt.Errorf("initial healthy-target snapshot is missing, stale, or from the future")
	}
	observations := make(map[string]InFlightObservation, len(before.InstanceIDs))
	for _, id := range before.InstanceIDs {
		if id == "" {
			return fmt.Errorf("healthy target has no instance ID")
		}
		if _, exists := observations[id]; exists {
			return fmt.Errorf("duplicate healthy target %q", id)
		}
		obs, readErr := c.Observations.InFlight(ctx, id)
		if readErr != nil {
			return fmt.Errorf("read in-flight observation for %q: %w", id, readErr)
		}
		observations[id] = obs
	}
	after, err := c.Targets.HealthyTargets(ctx)
	if err != nil {
		return fmt.Errorf("recheck healthy targets: %w", err)
	}
	if !before.ObservedAt.UTC().Truncate(time.Minute).Equal(after.ObservedAt.UTC().Truncate(time.Minute)) {
		return fmt.Errorf("observation window changed during collection")
	}
	if len(after.InstanceIDs) != len(observations) {
		return fmt.Errorf("healthy target membership changed during collection")
	}
	for _, id := range after.InstanceIDs {
		if _, ok := observations[id]; !ok {
			return fmt.Errorf("healthy target membership changed during collection")
		}
	}
	now := c.Now()
	if !after.ObservedAt.UTC().Truncate(time.Minute).Equal(now.UTC().Truncate(time.Minute)) {
		return fmt.Errorf("observation window changed before publication")
	}
	value, err := HealthyInFlightAverage(after, observations, now, c.MaxAge)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.Publisher.PublishInFlight(ctx, now, value); err != nil {
		return fmt.Errorf("publish in-flight aggregate: %w", err)
	}
	return nil
}
