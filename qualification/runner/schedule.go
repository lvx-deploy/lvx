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

// Package runner schedules maintainer qualification work. Only the adapter
// inspects a project or issues commands. Decisions never imply AWS approval.
package runner

import (
	"errors"
	"fmt"
	"iter"
	"time"
)

type Row struct {
	ID, Instance string
	GPUs, VCPUs  int
}

type Usage struct {
	CPU         map[string]int
	Used, Limit int
}

func (u Usage) size(r Row) (int, error) {
	n := u.CPU[r.Instance]
	if n <= 0 || r.GPUs < 1 || n*r.GPUs > r.VCPUs {
		return 0, fmt.Errorf("unverified worker size for %s", r.ID)
	}
	return n, nil
}

// Admit returns only an ordered prefix. A second rejection cannot invalidate
// the first admission, but an unknown worker size invalidates the sample.
func (u Usage) Admit(rows []Row, workers int, check func(map[string]int, int) error) (int, error) {
	if workers < 1 || workers > 2 || len(rows) == 0 {
		return 0, fmt.Errorf("invalid campaign build selection")
	}
	demand := map[string]int{}
	for i, r := range rows[:min(len(rows), workers)] {
		if _, err := u.size(r); err != nil {
			return 0, err
		}
		demand[r.Instance]++
		if err := check(demand, u.Limit); err != nil {
			if i == 0 {
				return 0, err
			}
			return i, nil
		}
	}
	return min(len(rows), workers), nil
}

func (u Usage) Overlap(current, next Row) (bool, error) {
	service, err := u.size(current)
	worker, other := u.size(next)
	if err != nil || other != nil || u.Used < service || current.GPUs != 2 || next.GPUs != 2 {
		return false, fmt.Errorf("cannot establish pipeline GPU occupancy")
	}
	return u.Used+worker <= u.Limit, nil
}

type Step struct {
	Row   int
	Build bool
}

// Steps reads verified progress after every operation. Only the adapter may
// advance it, including when a detached build settles during a service test.
func Steps(total, served int, pipeline bool, verified func() int) iter.Seq2[Step, error] {
	return func(yield func(Step, error) bool) {
		last := verified()
		if served < 0 || served > last || last > total {
			yield(Step{}, errors.New("invalid recovery position"))
			return
		}
		for i := served; i < total; i++ {
			for last < total && (!pipeline || i == last) {
				if !yield(Step{i, true}, nil) {
					return
				}
				n := verified()
				if n <= last || n > total {
					yield(Step{}, errors.New("invalid batch progress"))
					return
				}
				last = n
			}
			if !yield(Step{i, false}, nil) {
				return
			}
			n := verified()
			if n < last || n > total || n > last+1 {
				yield(Step{}, errors.New("invalid service progress"))
				return
			}
			last = n
		}
	}
}

var Rejected = errors.New("image worker blocked by insufficient EC2 capacity")
var Exhausted = errors.New("EC2 capacity retries exhausted before image launch")
var delays = []time.Duration{2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute}

// Retry accepts only a definitive no-launch rejection. A wrapped error may
// include an unrelated failure and must stop submissions.
func Retry(start int, launch func() error, checkpoint func(int, time.Duration) error, wait func(time.Duration) error) error {
	if start < 0 || start > len(delays) {
		return Exhausted
	}
	for attempt := start; ; attempt++ {
		if err := launch(); err != Rejected {
			return err
		}
		var delay time.Duration
		if attempt < len(delays) {
			delay = delays[attempt]
		}
		if err := checkpoint(attempt, delay); err != nil {
			return err
		}
		if delay == 0 {
			return Exhausted
		}
		if err := wait(delay); err != nil {
			return err
		}
	}
}

func Continuation(action string, idle, saved, teardown bool) error {
	if idle == saved {
		return errors.New("campaign has no unique continuation point")
	}
	if action == "cleanup" {
		return nil
	}
	if teardown {
		return errors.New("teardown can only continue with cleanup")
	}
	if saved && action != "recover" {
		return errors.New("unverified savepoint requires recover or cleanup")
	}
	if idle && action != "resume" {
		return errors.New("use resume for an idle pause")
	}
	return nil
}
