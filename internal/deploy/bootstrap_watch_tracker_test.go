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
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"testing"
	"time"
)

func TestBootstrapWatchTracker_UnusedStreak(t *testing.T) {
	withBootstrapThresholds(t, 5*time.Minute, serviceBootstrapFailedHealthFailAfter, serviceBootstrapReplacementFailedHealthFailAfter, func() {
		now := time.Date(2026, 8, 16, 18, 0, 0, 0, time.UTC)
		tracker := newBootstrapWatchTracker(func() time.Time { return now })

		unused := []deployment.ServiceBootstrapStatus{{
			ServiceID:   "srv-1",
			ServiceName: "api",
			Healthy:     0,
			Total:       1,
			UnusedCount: 1,
			InstanceIDs: []string{"i-aaa"},
			Summary:     "i-aaa=unused (Target.NotInUse)",
		}}

		if err := tracker.observe(unused); err != nil {
			t.Fatalf("first unused poll should not fail: %v", err)
		}

		now = now.Add(4 * time.Minute)
		if err := tracker.observe(unused); err != nil {
			t.Fatalf("unused under threshold should not fail: %v", err)
		}

		now = now.Add(time.Minute)
		err := tracker.observe(unused)
		if err == nil {
			t.Fatal("expected unused early-fail after threshold")
		}
		if !strings.Contains(err.Error(), "not routing") || !strings.Contains(err.Error(), "Instance.NotInUse") {
			t.Fatalf("error=%q", err)
		}
	})
}

func TestBootstrapWatchTracker_UnusedStreakResets(t *testing.T) {
	withBootstrapThresholds(t, 5*time.Minute, serviceBootstrapFailedHealthFailAfter, serviceBootstrapReplacementFailedHealthFailAfter, func() {
		now := time.Date(2026, 8, 16, 18, 0, 0, 0, time.UTC)
		tracker := newBootstrapWatchTracker(func() time.Time { return now })

		unused := deployment.ServiceBootstrapStatus{
			ServiceID:   "srv-1",
			ServiceName: "api",
			Healthy:     0,
			Total:       1,
			UnusedCount: 1,
			InstanceIDs: []string{"i-aaa"},
			Summary:     "i-aaa=unused (Target.NotInUse)",
		}
		initial := deployment.ServiceBootstrapStatus{
			ServiceID:   "srv-1",
			ServiceName: "api",
			Healthy:     0,
			Total:       1,
			UnusedCount: 0,
			InstanceIDs: []string{"i-aaa"},
			Summary:     "i-aaa=initial",
		}

		_ = tracker.observe([]deployment.ServiceBootstrapStatus{unused})
		now = now.Add(4 * time.Minute)
		_ = tracker.observe([]deployment.ServiceBootstrapStatus{unused})
		now = now.Add(time.Second)
		if err := tracker.observe([]deployment.ServiceBootstrapStatus{initial}); err != nil {
			t.Fatalf("non-unused poll should clear streak: %v", err)
		}
		now = now.Add(4 * time.Minute)
		if err := tracker.observe([]deployment.ServiceBootstrapStatus{unused}); err != nil {
			t.Fatalf("new unused streak under threshold should not fail: %v", err)
		}
	})
}

func TestBootstrapWatchTracker_FailedHealthFirstInstanceUsesFullBudget(t *testing.T) {
	withBootstrapThresholds(t, time.Hour, 45*time.Minute, time.Hour, func() {
		now := time.Date(2026, 8, 16, 18, 0, 0, 0, time.UTC)
		tracker := newBootstrapWatchTracker(func() time.Time { return now })

		st := []deployment.ServiceBootstrapStatus{{
			ServiceID:             "srv-1",
			ServiceName:           "api",
			Healthy:               0,
			Total:                 1,
			UnhealthyFailedChecks: 1,
			InstanceIDs:           []string{"i-aaa"},
			Summary:               "i-aaa=unhealthy (Target.FailedHealthChecks)",
		}}
		if err := tracker.observe(st); err != nil {
			t.Fatalf("start: %v", err)
		}
		now = now.Add(44 * time.Minute)
		if err := tracker.observe(st); err != nil {
			t.Fatalf("under 45m should not fail: %v", err)
		}
		now = now.Add(time.Minute)
		err := tracker.observe(st)
		if err == nil {
			t.Fatal("expected FailedHealthChecks failure at the full 45m budget")
		}
		if !strings.Contains(err.Error(), "instances failing health checks") {
			t.Fatalf("error=%q", err)
		}
	})
}

func TestBootstrapWatchTracker_ReplacementFailedHealthFaster(t *testing.T) {
	withBootstrapThresholds(t, time.Hour, time.Hour, 5*time.Minute, func() {
		now := time.Date(2026, 8, 16, 18, 0, 0, 0, time.UTC)
		tracker := newBootstrapWatchTracker(func() time.Time { return now })

		first := []deployment.ServiceBootstrapStatus{{
			ServiceID:             "srv-1",
			ServiceName:           "api",
			Healthy:               0,
			Total:                 1,
			UnhealthyFailedChecks: 1,
			InstanceIDs:           []string{"i-aaa"},
			Summary:               "i-aaa=unhealthy (Target.FailedHealthChecks)",
		}}
		if err := tracker.observe(first); err != nil {
			t.Fatalf("first: %v", err)
		}

		now = now.Add(20 * time.Minute)
		second := []deployment.ServiceBootstrapStatus{{
			ServiceID:             "srv-1",
			ServiceName:           "api",
			Healthy:               0,
			Total:                 1,
			UnhealthyFailedChecks: 1,
			InstanceIDs:           []string{"i-bbb"},
			Summary:               "i-bbb=unhealthy (Target.FailedHealthChecks)",
		}}
		err := tracker.observe(second)
		if err == nil {
			t.Fatal("expected replacement FailedHealthChecks early-fail")
		}
		if !strings.Contains(err.Error(), "replaced") || !strings.Contains(err.Error(), "2 instances") {
			t.Fatalf("error=%q", err)
		}
	})
}

func TestBootstrapWatchTracker_HealthyNeverFails(t *testing.T) {
	withBootstrapThresholds(t, time.Minute, time.Minute, time.Minute, func() {
		now := time.Date(2026, 8, 16, 18, 0, 0, 0, time.UTC)
		tracker := newBootstrapWatchTracker(func() time.Time { return now })

		_ = tracker.observe([]deployment.ServiceBootstrapStatus{{
			ServiceID:             "srv-1",
			ServiceName:           "api",
			Healthy:               0,
			Total:                 1,
			UnhealthyFailedChecks: 1,
			InstanceIDs:           []string{"i-aaa"},
		}})
		now = now.Add(2 * time.Minute)
		_ = tracker.observe([]deployment.ServiceBootstrapStatus{{
			ServiceID:             "srv-1",
			ServiceName:           "api",
			Healthy:               0,
			Total:                 1,
			UnhealthyFailedChecks: 1,
			InstanceIDs:           []string{"i-bbb"},
		}})
		now = now.Add(2 * time.Minute)
		if err := tracker.observe([]deployment.ServiceBootstrapStatus{{
			ServiceID:   "srv-1",
			ServiceName: "api",
			Healthy:     1,
			Total:       1,
			Ready:       true,
			InstanceIDs: []string{"i-bbb"},
		}}); err != nil {
			t.Fatalf("healthy status should never early-fail: %v", err)
		}
	})
}

func TestBootstrapWatchTracker_InitialNotFailedHealth(t *testing.T) {
	withBootstrapThresholds(t, serviceBootstrapUnusedFailAfter, 5*time.Minute, serviceBootstrapReplacementFailedHealthFailAfter, func() {
		now := time.Date(2026, 8, 16, 18, 0, 0, 0, time.UTC)
		tracker := newBootstrapWatchTracker(func() time.Time { return now })

		st := []deployment.ServiceBootstrapStatus{{
			ServiceID:   "srv-1",
			ServiceName: "api",
			Healthy:     0,
			Total:       1,
			InstanceIDs: []string{"i-aaa"},
			Summary:     "i-aaa=initial",
		}}
		if err := tracker.observe(st); err != nil {
			t.Fatalf("start: %v", err)
		}
		now = now.Add(20 * time.Minute)
		if err := tracker.observe(st); err != nil {
			t.Fatalf("initial-only must not early-fail: %v", err)
		}
	})
}

func TestBootstrapWatchAllowsSlowInitialInstance(t *testing.T) {
	if serviceBootstrapWatchTimeout != deployment.ServiceBootstrapTimeout || serviceBootstrapFailedHealthFailAfter != deployment.ServiceBootstrapTimeout {
		t.Fatal("collective watch and failed health threshold must share the service bootstrap deadline")
	}
	now := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	tracker := newBootstrapWatchTracker(func() time.Time { return now })
	status := []deployment.ServiceBootstrapStatus{{ServiceID: "srv-1", ServiceName: "api", Total: 1, UnhealthyFailedChecks: 1, InstanceIDs: []string{"i-1"}}}
	if err := tracker.observe(status); err != nil {
		t.Fatal(err)
	}
	now = now.Add(46 * time.Minute)
	if err := tracker.observe(status); err != nil {
		t.Fatalf("slow initial instance must retain the full startup budget: %v", err)
	}
}
