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

package clioutput

import "context"

type presenterKey struct{}

// WithPresenter stores p in ctx for retrieval via FromContext.
func WithPresenter(ctx context.Context, p Presenter) context.Context {
	return context.WithValue(ctx, presenterKey{}, p)
}

// FromContext returns the Presenter stored by WithPresenter, or a new
// ConsolePresenter when none is present (safe for tests and commands without a presenter).
func FromContext(ctx context.Context) Presenter {
	if ctx != nil {
		if p, ok := ctx.Value(presenterKey{}).(Presenter); ok && p != nil {
			return p
		}
	}
	return NewConsolePresenter()
}

// ConsoleFromContext returns the ConsolePresenter from ctx when present,
// otherwise a new ConsolePresenter. Prefer this when styles or Confirm are needed.
func ConsoleFromContext(ctx context.Context) *ConsolePresenter {
	if cp, ok := FromContext(ctx).(*ConsolePresenter); ok && cp != nil {
		return cp
	}
	return NewConsolePresenter()
}
