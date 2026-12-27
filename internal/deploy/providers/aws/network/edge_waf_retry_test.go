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
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/wafv2"
	wafv2types "github.com/aws/aws-sdk-go-v2/service/wafv2/types"
)

type associateRetryFake struct {
	EdgeWAFAPI
	err      error
	failures int
	calls    int
}

func (f *associateRetryFake) AssociateWebACL(context.Context, *wafv2.AssociateWebACLInput, ...func(*wafv2.Options)) (*wafv2.AssociateWebACLOutput, error) {
	f.calls++
	if f.calls <= f.failures {
		return nil, f.err
	}
	return &wafv2.AssociateWebACLOutput{}, nil
}

func TestAssociateWebACLRetriesUnavailableEntity(t *testing.T) {
	fake := &associateRetryFake{err: fmt.Errorf("wrapped: %w", &wafv2types.WAFUnavailableEntityException{}), failures: 2}
	waits := 0
	err := associateWebACLWithRetry(context.Background(), fake, &wafv2.AssociateWebACLInput{}, func(_ context.Context, d time.Duration) error {
		waits++
		if d != edgeWAFAssociateRetryInterval {
			t.Fatalf("delay = %v", d)
		}
		return nil
	})
	if err != nil || fake.calls != 3 || waits != 2 {
		t.Fatalf("error = %v, calls = %d, waits = %d", err, fake.calls, waits)
	}
}

func TestAssociateWebACLRetryStopsForOtherErrorsAndCancellation(t *testing.T) {
	t.Run("non-transient", func(t *testing.T) {
		want := errors.New("access denied")
		fake := &associateRetryFake{err: want, failures: 1}
		err := associateWebACLWithRetry(context.Background(), fake, &wafv2.AssociateWebACLInput{}, func(context.Context, time.Duration) error {
			t.Fatal("unexpected retry")
			return nil
		})
		if !errors.Is(err, want) || fake.calls != 1 {
			t.Fatalf("error = %v, calls = %d", err, fake.calls)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		fake := &associateRetryFake{err: &wafv2types.WAFUnavailableEntityException{}, failures: 2}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := associateWebACLWithRetry(ctx, fake, &wafv2.AssociateWebACLInput{}, waitEdgeWAFAssociateRetry)
		if !errors.Is(err, context.Canceled) || fake.calls != 1 {
			t.Fatalf("error = %v, calls = %d", err, fake.calls)
		}
	})
	t.Run("exhausted", func(t *testing.T) {
		want := &wafv2types.WAFUnavailableEntityException{}
		fake := &associateRetryFake{err: want, failures: edgeWAFAssociateAttempts}
		err := associateWebACLWithRetry(context.Background(), fake, &wafv2.AssociateWebACLInput{}, func(context.Context, time.Duration) error { return nil })
		if !errors.Is(err, want) || fake.calls != edgeWAFAssociateAttempts {
			t.Fatalf("error = %v, calls = %d", err, fake.calls)
		}
	})
}
