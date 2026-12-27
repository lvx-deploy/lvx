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

// Package steprunner executes one journaled resource step. Component lifecycle,
// ordering, and resource-specific readiness remain with the caller.
package steprunner

import (
	"context"
	"errors"
	"fmt"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types/state"
)

type Step struct {
	Key       string
	Name      string
	Execute   func(context.Context) error
	WrapError func(error) error
}

type Observer func(context.Context, string, string, state.Status, string, string) error

type Options struct {
	Ready      bool
	SkipReason string
	Observe    Observer
	// BeforeRun can report component-owned substeps instead of one running event.
	BeforeRun func(context.Context) error
	// Deferred classifies a non-failure stop owned by the caller, such as DNS waiting.
	Deferred func(error) bool
	// Hooks run at the existing resource/journal boundaries.
	AfterSkip    func()
	AfterExecute func()
	OnFailure    func()
	// LeaveRunning is used when the caller completes the step after an external watch.
	LeaveRunning bool
}

type Result struct {
	Skipped         bool
	Deferred        bool
	OperationFailed bool
}

// Run propagates ctx to the operation and observer, and never masks an operation
// failure if recording that failure also fails.
func Run(ctx context.Context, step Step, options Options) (Result, error) {
	if step.Execute == nil {
		return Result{}, fmt.Errorf("missing execute binding for step %s", step.Key)
	}
	emit := func(status state.Status, message, detail string) error {
		if options.Observe == nil {
			return nil
		}
		if err := options.Observe(ctx, step.Key, step.Name, status, message, detail); err != nil {
			return fmt.Errorf("failed to emit %s step event for %s: %w", status, step.Key, err)
		}
		return nil
	}
	if options.Ready {
		if err := emit(state.StatusSkipped, options.SkipReason, ""); err != nil {
			return Result{}, err
		}
		if options.AfterSkip != nil {
			options.AfterSkip()
		}
		return Result{Skipped: true}, nil
	}
	if options.BeforeRun != nil {
		if err := options.BeforeRun(ctx); err != nil {
			return Result{}, err
		}
	} else if err := emit(state.StatusRunning, "", ""); err != nil {
		return Result{}, err
	}
	if err := step.Execute(ctx); err != nil {
		if options.Deferred != nil && options.Deferred(err) {
			return Result{Deferred: true}, err
		}
		if options.OnFailure != nil {
			options.OnFailure()
		}
		wrapped := fmt.Errorf("%s failed: %w", step.Name, err)
		if step.WrapError != nil {
			wrapped = step.WrapError(err)
		}
		failure := &deployment.StepError{StepKey: step.Key, Err: wrapped}
		if observerErr := emit(state.StatusFailed, "", err.Error()); observerErr != nil {
			return Result{OperationFailed: true}, errors.Join(failure, observerErr)
		}
		return Result{OperationFailed: true}, failure
	}
	if options.AfterExecute != nil {
		options.AfterExecute()
	}
	if !options.LeaveRunning {
		if err := emit(state.StatusSuccess, "", ""); err != nil {
			return Result{}, err
		}
	}
	return Result{}, nil
}
