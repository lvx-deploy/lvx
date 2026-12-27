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

package network

import (
	"context"

	"lvx-deploy/internal/awsapierr"
)

// describeExistingIDs keeps ids that still exist after a batch describe.
func describeExistingIDs(
	ctx context.Context,
	ids []string,
	describe func(context.Context, []string) (map[string]struct{}, error),
	wrapDescribeErr func(error) error,
) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	present, err := describe(ctx, ids)
	if awsapierr.NotFound(err) {
		return nil, nil
	}
	if err != nil {
		if wrapDescribeErr != nil {
			return nil, wrapDescribeErr(err)
		}
		return nil, err
	}
	remaining := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := present[id]; ok {
			remaining = append(remaining, id)
		}
	}
	return remaining, nil
}

// singleResourceExists reports whether id is present; API not-found → false.
func singleResourceExists(
	ctx context.Context,
	id string,
	describe func(context.Context, string) (bool, error),
	wrapDescribeErr func(error) error,
) (bool, error) {
	if id == "" {
		return false, nil
	}
	found, err := describe(ctx, id)
	if awsapierr.NotFound(err) {
		return false, nil
	}
	if err != nil {
		if wrapDescribeErr != nil {
			return false, wrapDescribeErr(err)
		}
		return false, err
	}
	return found, nil
}
