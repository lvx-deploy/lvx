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
	"testing"
	"time"
)

func TestHealthyInFlightAverageRequiresFreshCompleteCoverage(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	targets := HealthyTargets{InstanceIDs: []string{"i-a", "i-b"}, ObservedAt: now}
	values := map[string]InFlightObservation{
		"i-a": {Count: 0, ObservedAt: now},
		"i-b": {Count: 4, ObservedAt: now},
		"old": {Count: 100, ObservedAt: now},
	}
	got, err := HealthyInFlightAverage(targets, values, now, time.Minute)
	if err != nil || got != 2 {
		t.Fatalf("average = %v, error = %v; want 2", got, err)
	}
	delete(values, "i-b")
	if _, err := HealthyInFlightAverage(targets, values, now, time.Minute); err == nil {
		t.Fatal("missing observation was treated as zero")
	}
	values["i-b"] = InFlightObservation{Count: 4, ObservedAt: now.Add(-time.Minute - time.Nanosecond)}
	if _, err := HealthyInFlightAverage(targets, values, now, time.Minute); err == nil {
		t.Fatal("stale observation was accepted")
	}
	values["i-b"] = InFlightObservation{Count: 4, ObservedAt: now.Add(time.Second)}
	if _, err := HealthyInFlightAverage(targets, values, now, time.Minute); err == nil {
		t.Fatal("future observation was accepted")
	}
}

func TestHealthyInFlightAverageRejectsInvalidMembership(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	values := map[string]InFlightObservation{"i-a": {Count: 0, ObservedAt: now}}
	for _, targets := range []HealthyTargets{
		{ObservedAt: now},
		{InstanceIDs: []string{"i-a", "i-a"}, ObservedAt: now},
		{InstanceIDs: []string{""}, ObservedAt: now},
		{InstanceIDs: []string{"i-a"}, ObservedAt: now.Add(-2 * time.Minute)},
	} {
		if _, err := HealthyInFlightAverage(targets, values, now, time.Minute); err == nil {
			t.Fatalf("invalid target snapshot accepted: %#v", targets)
		}
	}
	got, err := HealthyInFlightAverage(HealthyTargets{InstanceIDs: []string{"i-a"}, ObservedAt: now}, values, now, time.Minute)
	if err != nil || got != 0 {
		t.Fatalf("fresh zero = %v, error = %v", got, err)
	}
}
