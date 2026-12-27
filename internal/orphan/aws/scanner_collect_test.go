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

package aws

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"lvx-deploy/internal/orphan"
)

func TestRunScanCollectorsMergesResults(t *testing.T) {
	t.Parallel()
	collectors := []scanCollector{
		func(context.Context) ([]orphan.Record, int, error) {
			return []orphan.Record{{ResourceID: "a", DeletionOrder: 2}}, 3, nil
		},
		func(context.Context) ([]orphan.Record, int, error) {
			return []orphan.Record{{ResourceID: "b", DeletionOrder: 1}}, 5, nil
		},
	}
	records, scanned, err := runScanCollectors(context.Background(), collectors)
	if err != nil {
		t.Fatal(err)
	}
	if scanned != 8 {
		t.Fatalf("scanned = %d, want 8", scanned)
	}
	if len(records) != 2 {
		t.Fatalf("records = %#v", records)
	}
}

func TestRunScanCollectorsRunsInParallel(t *testing.T) {
	t.Parallel()
	const workers = 6
	var concurrent int32
	var peak int32

	slow := func(context.Context) ([]orphan.Record, int, error) {
		cur := atomic.AddInt32(&concurrent, 1)
		defer atomic.AddInt32(&concurrent, -1)
		for {
			prev := atomic.LoadInt32(&peak)
			if cur <= prev || atomic.CompareAndSwapInt32(&peak, prev, cur) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		return nil, 1, nil
	}

	collectors := make([]scanCollector, workers)
	for i := range collectors {
		collectors[i] = slow
	}

	start := time.Now()
	if _, _, err := runScanCollectors(context.Background(), collectors); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)

	if peak < 2 {
		t.Fatalf("expected parallel collectors, peak concurrency = %d", peak)
	}
	// Sequential would be ~workers * 30ms; parallel should finish well under that.
	if elapsed >= time.Duration(workers)*25*time.Millisecond {
		t.Fatalf("collectors appear sequential: %v", elapsed)
	}
}

func TestRunScanCollectorsPropagatesError(t *testing.T) {
	t.Parallel()
	collectors := []scanCollector{
		func(context.Context) ([]orphan.Record, int, error) {
			return nil, 0, context.Canceled
		},
		func(context.Context) ([]orphan.Record, int, error) {
			time.Sleep(50 * time.Millisecond)
			return nil, 1, nil
		},
	}
	_, _, err := runScanCollectors(context.Background(), collectors)
	if err == nil {
		t.Fatal("expected error")
	}
}
