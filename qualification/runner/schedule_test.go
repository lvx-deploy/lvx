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

package runner

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestSteps(t *testing.T) {
	for _, tc := range []struct {
		built, served, workers int
		overlap                bool
		order                  []int
	}{
		{0, 0, 1, true, []int{-1, 1, -2, 2, -3, 3}},
		{0, 0, 2, true, []int{-1, 1, 2, 3}},
		{1, 1, 2, true, []int{-2, 2, 3}},
		{0, 0, 1, false, []int{-1, -1, -1, 1, 2, 3}},
	} {
		var got []int
		n := tc.built
		for op, err := range Steps(3, tc.served, tc.overlap, func() int { return n }) {
			if err != nil {
				t.Fatal(err)
			}
			id := op.Row + 1
			if op.Build {
				n += tc.workers
				id = -id
			} else if tc.workers == 2 && n < 3 {
				n++
			}
			got = append(got, id)
		}
		if !slices.Equal(got, tc.order) {
			t.Fatal(got)
		}
	}
}
func TestStop(t *testing.T) {
	n := 0
	disk := errors.New("disk")
	err := Retry(0, func() error { n++; return Rejected }, func(int, time.Duration) error { return disk }, func(time.Duration) error { panic("wait") })
	if n != 1 || err != disk {
		t.Fatal(n, err)
	}
	if Continuation("resume", false, true, false) == nil || Continuation("recover", false, true, true) == nil || Continuation("cleanup", false, true, true) != nil {
		t.Fatal("unsafe continuation")
	}
}

func TestResumeCapacity(t *testing.T) {
	calls := 0
	var waited []time.Duration
	err := Retry(2, func() error { calls++; return Rejected }, func(int, time.Duration) error { return nil }, func(d time.Duration) error { waited = append(waited, d); return nil })
	if err != Exhausted || calls != 3 || !slices.Equal(waited, []time.Duration{10 * time.Minute, 15 * time.Minute}) {
		t.Fatal(calls, waited, err)
	}
}
