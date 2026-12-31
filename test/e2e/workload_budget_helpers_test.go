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
	"fmt"
	"time"
)

// workloadBudget is a conservative pre-spend estimate, not an AWS billing
// limit. The run sheet must price every resource and bound transfer separately;
// incomplete or stale price inputs must stop the run. AWS billing can lag.
type workloadBudget struct {
	CeilingCents        int64
	Uncapped            bool  // Explicit approval. A missing ceiling alone is invalid.
	Completion          bool  // Stop at the spending reserve unless the maintainer supplied an earlier cutoff.
	HourlyEnvelopeCents int64 // all concurrent resources at their maximum
	FixedEnvelopeCents  int64 // all bounded non-hourly charges
	CleanupReserveCents int64
	Started             time.Time
	WorkDeadline        time.Time
	window              *workWindow
}

// Keep the last cent available for rounding. The mutation gate stops at
// equality, so no new step can start against the cleanup reserve.
func (b workloadBudget) spendingLimit() (time.Time, error) {
	if b.CeilingCents < 0 || (b.CeilingCents == 0) != b.Uncapped || b.CeilingCents > 1000000 || b.HourlyEnvelopeCents <= 0 || b.HourlyEnvelopeCents > 1000000 ||
		b.FixedEnvelopeCents <= 0 || b.FixedEnvelopeCents > 1000000 || b.CleanupReserveCents <= 0 || b.CleanupReserveCents > 1000000 || b.Started.IsZero() {
		return time.Time{}, fmt.Errorf("budget requires bounded prices, a ceiling or explicit uncapped approval, start and cleanup reserve")
	}
	if b.Uncapped {
		return time.Time{}, nil
	}
	available := b.CeilingCents - b.FixedEnvelopeCents - b.CleanupReserveCents
	if available <= 1 {
		return time.Time{}, fmt.Errorf("no work budget remains after fixed costs and cleanup")
	}
	seconds := (available - 1) * 3600 / b.HourlyEnvelopeCents
	return b.Started.Add(time.Duration(seconds) * time.Second), nil
}

func (b workloadBudget) validate() error {
	limit, err := b.spendingLimit()
	if err != nil {
		return err
	}
	if b.Uncapped && b.Completion && b.WorkDeadline.IsZero() {
		return nil
	}
	if !b.WorkDeadline.After(b.Started) || (b.Completion && !b.WorkDeadline.Equal(limit)) ||
		(!b.Completion && b.WorkDeadline.Sub(b.Started) > 24*time.Hour) {
		return fmt.Errorf("invalid work cutoff for the selected budget")
	}
	maximum, err := b.estimatedCents(b.WorkDeadline)
	if err != nil || (!b.Uncapped && maximum+b.CleanupReserveCents > b.CeilingCents) {
		return fmt.Errorf("estimated worst-case cost plus cleanup reserve exceeds the approved ceiling")
	}
	return nil
}

func (b workloadBudget) estimatedCents(now time.Time) (int64, error) {
	if now.Before(b.Started) {
		return 0, fmt.Errorf("budget clock precedes run start")
	}
	seconds := int64((now.Sub(b.Started) + time.Second - 1) / time.Second)
	return b.FixedEnvelopeCents + (seconds*b.HourlyEnvelopeCents+3599)/3600, nil
}

func (b workloadBudget) check(now time.Time) error {
	b = b.current()
	if err := b.validate(); err != nil {
		return err
	}
	if !b.WorkDeadline.IsZero() && !now.Before(b.WorkDeadline) {
		if b.Completion {
			return fmt.Errorf("estimated spending reached the cleanup reserve")
		}
		return fmt.Errorf("work deadline reached; begin cleanup")
	}
	spent, err := b.estimatedCents(now)
	if err != nil {
		return err
	}
	if !b.Uncapped && spent+b.CleanupReserveCents >= b.CeilingCents {
		return fmt.Errorf("estimated spending reached the cleanup reserve")
	}
	return nil
}
