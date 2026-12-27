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
	"errors"
	"testing"
	"time"
)

type telemetryTargets struct {
	snapshots []HealthyTargets
	reads     int
}

func (f *telemetryTargets) HealthyTargets(context.Context) (HealthyTargets, error) {
	if f.reads >= len(f.snapshots) {
		return HealthyTargets{}, errors.New("no snapshot")
	}
	snapshot := f.snapshots[f.reads]
	f.reads++
	return snapshot, nil
}

type telemetryObservations struct {
	values map[string]InFlightObservation
	err    error
}

func (f telemetryObservations) InFlight(_ context.Context, id string) (InFlightObservation, error) {
	if f.err != nil {
		return InFlightObservation{}, f.err
	}
	return f.values[id], nil
}

type telemetryPublisher struct {
	values []float64
	err    error
}

func (f *telemetryPublisher) PublishInFlight(_ context.Context, _ time.Time, value float64) error {
	f.values = append(f.values, value)
	return f.err
}

func TestFleetTelemetryPublishesOnlyCompleteStableObservations(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	initial := HealthyTargets{InstanceIDs: []string{"i-a", "i-b"}, ObservedAt: now}
	values := map[string]InFlightObservation{
		"i-a": {Count: 0, ObservedAt: now},
		"i-b": {Count: 4, ObservedAt: now},
	}
	for _, tc := range []struct {
		name       string
		after      HealthyTargets
		values     map[string]InFlightObservation
		readErr    error
		wantErr    bool
		wantCalled bool
	}{
		{name: "complete", after: HealthyTargets{InstanceIDs: []string{"i-b", "i-a"}, ObservedAt: now}, values: values, wantCalled: true},
		{name: "membership changed", after: HealthyTargets{InstanceIDs: []string{"i-a", "i-c"}, ObservedAt: now}, values: values, wantErr: true},
		{name: "missing observation", after: initial, values: map[string]InFlightObservation{"i-a": values["i-a"]}, wantErr: true},
		{name: "read error", after: initial, values: values, readErr: errors.New("unavailable"), wantErr: true},
		{name: "stale membership", after: HealthyTargets{InstanceIDs: []string{"i-a", "i-b"}, ObservedAt: now.Add(-2 * time.Minute)}, values: values, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			publisher := &telemetryPublisher{}
			collector := FleetTelemetryCollector{
				Targets:      &telemetryTargets{snapshots: []HealthyTargets{initial, tc.after}},
				Observations: telemetryObservations{values: tc.values, err: tc.readErr},
				Publisher:    publisher,
				Now:          func() time.Time { return now },
				MaxAge:       time.Minute,
			}
			err := collector.CollectAndPublish(context.Background())
			if (err != nil) != tc.wantErr || (len(publisher.values) > 0) != tc.wantCalled {
				t.Fatalf("error=%v, published=%v", err, publisher.values)
			}
			if tc.wantCalled && publisher.values[0] != 2 {
				t.Fatalf("aggregate=%v, want 2", publisher.values[0])
			}
		})
	}
}

func TestFleetTelemetryPublishesRealZeroAndHonorsCancellation(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	snapshot := HealthyTargets{InstanceIDs: []string{"i-a"}, ObservedAt: now}
	makeCollector := func(p *telemetryPublisher) FleetTelemetryCollector {
		return FleetTelemetryCollector{
			Targets:      &telemetryTargets{snapshots: []HealthyTargets{snapshot, snapshot}},
			Observations: telemetryObservations{values: map[string]InFlightObservation{"i-a": {ObservedAt: now}}},
			Publisher:    p,
			Now:          func() time.Time { return now },
			MaxAge:       time.Minute,
		}
	}
	publisher := &telemetryPublisher{}
	if err := makeCollector(publisher).CollectAndPublish(context.Background()); err != nil || len(publisher.values) != 1 || publisher.values[0] != 0 {
		t.Fatalf("zero: error=%v, published=%v", err, publisher.values)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	publisher = &telemetryPublisher{}
	if err := makeCollector(publisher).CollectAndPublish(cancelled); !errors.Is(err, context.Canceled) || len(publisher.values) != 0 {
		t.Fatalf("cancelled: error=%v, published=%v", err, publisher.values)
	}
}

// A missing target must suppress the entire fleet value until all remaining
// healthy targets have fresh observations. Once membership changes, the
// surviving target can publish again without reusing the lost target's data.
func TestFleetTelemetryRecoversAfterMissingObservationAndTargetLoss(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 10, 0, time.UTC)
	publisher := &telemetryPublisher{}
	collect := func(ids []string, values map[string]InFlightObservation) error {
		snapshot := HealthyTargets{InstanceIDs: ids, ObservedAt: now}
		collector := FleetTelemetryCollector{
			Targets:      &telemetryTargets{snapshots: []HealthyTargets{snapshot, snapshot}},
			Observations: telemetryObservations{values: values},
			Publisher:    publisher,
			Now:          func() time.Time { return now },
			MaxAge:       30 * time.Second,
		}
		return collector.CollectAndPublish(context.Background())
	}
	values := map[string]InFlightObservation{
		"i-a": {Count: 2, ObservedAt: now},
		"i-b": {Count: 4, ObservedAt: now},
	}
	if err := collect([]string{"i-a", "i-b"}, values); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	values["i-a"] = InFlightObservation{Count: 0, ObservedAt: now}
	if err := collect([]string{"i-a", "i-b"}, values); err == nil || len(publisher.values) != 1 {
		t.Fatalf("stale target: error=%v, published=%v", err, publisher.values)
	}
	if err := collect([]string{"i-a"}, values); err != nil {
		t.Fatal(err)
	}
	values["i-b"] = InFlightObservation{Count: 6, ObservedAt: now}
	if err := collect([]string{"i-a", "i-b"}, values); err != nil {
		t.Fatal(err)
	}
	if len(publisher.values) != 3 || publisher.values[0] != 3 || publisher.values[1] != 0 || publisher.values[2] != 3 {
		t.Fatalf("published = %v, want [3 0 3]", publisher.values)
	}
}
