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

package lvxauth

import (
	"math"
	"testing"
	"time"
)

func TestCompletedMinuteIntegratesBusyAndIdleTime(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	g := &InFlight{clock: func() time.Time { return now }}
	if _, _, ok := g.CompletedMinute(); ok {
		t.Fatal("partial minute must not produce a value")
	}
	now = now.Add(10 * time.Second)
	endFirst := g.begin()
	now = now.Add(10 * time.Second)
	endSecond := g.begin()
	now = now.Add(10 * time.Second)
	endFirst()
	now = now.Add(10 * time.Second)
	endSecond()
	now = now.Add(20 * time.Second)
	mean, start, ok := g.CompletedMinute()
	if !ok || !start.Equal(time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)) || math.Abs(mean-2.0/3.0) > 1e-12 {
		t.Fatalf("mean=%v start=%v ready=%v", mean, start, ok)
	}
	now = now.Add(time.Minute)
	mean, _, ok = g.CompletedMinute()
	if !ok || mean != 0 {
		t.Fatalf("idle minute: mean=%v ready=%v", mean, ok)
	}
}

func TestCompletedMinuteRejectsPartialWindowAndClockRollback(t *testing.T) {
	now := time.Date(2026, 11, 17, 12, 0, 30, 0, time.UTC)
	g := &InFlight{clock: func() time.Time { return now }}
	g.CompletedMinute()
	now = now.Add(30 * time.Second)
	if _, _, ok := g.CompletedMinute(); ok {
		t.Fatal("initial partial minute accepted")
	}
	now = now.Add(time.Minute)
	if mean, _, ok := g.CompletedMinute(); !ok || mean != 0 {
		t.Fatal("full idle window not accepted")
	}
	now = now.Add(-10 * time.Second)
	if _, _, ok := g.CompletedMinute(); ok {
		t.Fatal("clock rollback must invalidate completed sample")
	}
}
