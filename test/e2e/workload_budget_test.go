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

package e2e

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestWorkloadBudgetRequiresReserveAndStopsAtDeadline(t *testing.T) {
	start := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	budget := workloadBudget{CeilingCents: 5000, HourlyEnvelopeCents: 300, FixedEnvelopeCents: 1000, CleanupReserveCents: 1000, Started: start, WorkDeadline: start.Add(4 * time.Hour)}
	if err := budget.validate(); err != nil {
		t.Fatal(err)
	}
	if err := budget.check(start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if budget.check(budget.WorkDeadline) == nil {
		t.Fatal("deadline must stop further work")
	}
	budget.HourlyEnvelopeCents = 800
	if budget.validate() == nil {
		t.Fatal("worst-case estimate must leave cleanup reserve")
	}
	budget.HourlyEnvelopeCents = 300
	budget.FixedEnvelopeCents = 0
	if budget.validate() == nil {
		t.Fatal("missing fixed-cost envelope must fail closed")
	}
}

func TestWorkloadBudgetExplicitNoCeilingStillRequiresDeadline(t *testing.T) {
	start := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	budget := workloadBudget{NoCeiling: true, HourlyEnvelopeCents: 300, FixedEnvelopeCents: 1000, CleanupReserveCents: 1000, Started: start, WorkDeadline: start.Add(4 * time.Hour)}
	if err := budget.check(start.Add(3 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if budget.check(budget.WorkDeadline) == nil {
		t.Fatal("the work deadline still applies without a spending ceiling")
	}
	budget.CeilingCents = 5000
	if budget.validate() == nil {
		t.Fatal("contradictory ceiling settings must fail")
	}
}

func TestBoundedWorkloadChecksApprovedBudgetBeforeSteps(t *testing.T) {
	start := time.Now().Add(-time.Second)
	spec := workloadMatrixSpec{Row: workloadMatrixRows["regression"], Revision: strings.Repeat("a", 40), RuntimeDigest: "sha256:" + strings.Repeat("b", 64), MaxModelLen: 8192, MaxGVTvCPUs: 8, MaxGPUInstances: 1, SpendCeilingUSD: 50, Deadline: 4 * time.Hour, CleanupTimeout: time.Hour}
	budget := workloadBudget{CeilingCents: 5000, HourlyEnvelopeCents: 300, FixedEnvelopeCents: 1000, CleanupReserveCents: 1000, Started: start, WorkDeadline: start.Add(2 * time.Hour)}
	calls := 0
	step := workloadStep{Name: "build", Run: func(context.Context) error { calls++; return nil }}
	cleanup := workloadStep{Name: "cleanup", Run: func(context.Context) error { calls++; return nil }}
	_, err := executeBoundedWorkload(context.Background(), spec, budget, []workloadStep{step}, nil, cleanup)
	if err != nil || calls != 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	budget.CeilingCents = 4900
	_, err = executeBoundedWorkload(context.Background(), spec, budget, []workloadStep{step}, nil, cleanup)
	if err == nil || calls != 2 {
		t.Fatal("mismatched budget must stop before execution")
	}
}
