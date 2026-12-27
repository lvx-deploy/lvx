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

package scalingtelemetry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"time"

	"lvx-deploy/internal/servicescaling"
)

var ErrNotCollector = errors.New("this instance is not the current healthy collector")

const (
	MinSampleInterval = 5 * time.Second
	SampleJitter      = 5 * time.Second
	MaxSampleAge      = 30 * time.Second
	CallTimeout       = 8 * time.Second
)

// Run samples the local completed-window mean and collects serially. Failed or
// incomplete cycles never publish a substitute value, and do not affect the
// inference proxy. Context cancellation stops the worker.
func Run(ctx context.Context, adapter AWS, sample func() (float64, time.Time, bool), diagnostics io.Writer) {
	if sample == nil {
		return
	}
	cycle := func() {
		cycleCtx, cancel := context.WithTimeout(ctx, CallTimeout)
		defer cancel()
		mean, window, ready := sample()
		if !ready {
			return
		}
		if err := adapter.WriteObservation(cycleCtx, mean, window); err != nil {
			if diagnostics != nil && ctx.Err() == nil {
				fmt.Fprintf(diagnostics, "lvx-auth: scaling observation unavailable: %v\n", err)
			}
			return
		}
		collector := servicescaling.FleetTelemetryCollector{Targets: adapter, Observations: adapter, Publisher: adapter, Now: adapter.Now, MaxAge: MaxSampleAge}
		if err := collector.CollectAndPublish(cycleCtx); err != nil && !errors.Is(err, ErrNotCollector) && diagnostics != nil && ctx.Err() == nil {
			fmt.Fprintf(diagnostics, "lvx-auth: fleet scaling observation unavailable: %v\n", err)
		}
	}
	cycle()
	for {
		// Jitter spreads API calls across the fleet; the mean itself integrates
		// request activity continuously rather than sampling at these intervals.
		timer := time.NewTimer(MinSampleInterval + time.Duration(rand.Int64N(int64(SampleJitter))))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			cycle()
		}
	}
}
