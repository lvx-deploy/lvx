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

	"lvx-deploy/internal/orphan"

	"golang.org/x/sync/errgroup"
)

type scanCollector func(context.Context) ([]orphan.Record, int, error)

// runScanCollectors runs independent orphan collectors in parallel. Callers merge and sort records.
func runScanCollectors(ctx context.Context, collectors []scanCollector) ([]orphan.Record, int, error) {
	if len(collectors) == 0 {
		return nil, 0, nil
	}
	if len(collectors) == 1 {
		return collectors[0](ctx)
	}

	type partial struct {
		records []orphan.Record
		scanned int
	}
	partials := make([]partial, len(collectors))

	g, gctx := errgroup.WithContext(ctx)
	for i, collector := range collectors {
		i, collector := i, collector
		g.Go(func() error {
			records, scanned, err := collector(gctx)
			if err != nil {
				return err
			}
			partials[i] = partial{records: records, scanned: scanned}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, 0, err
	}

	var records []orphan.Record
	var scanned int
	for _, p := range partials {
		scanned += p.scanned
		records = append(records, p.records...)
	}
	return records, scanned, nil
}
