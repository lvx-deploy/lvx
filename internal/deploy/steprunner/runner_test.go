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

package steprunner

import (
	"context"
	"errors"
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types/state"
	"reflect"
	"testing"
)

func TestRunEventAndCheckpointOrder(t *testing.T) {
	for _, ready := range []bool{false, true} {
		var trace []string
		result, err := Run(context.Background(), Step{Key: "step", Name: "operation", Execute: func(context.Context) error { trace = append(trace, "execute"); return nil }}, Options{
			Ready: ready, SkipReason: "already done",
			Observe: func(_ context.Context, _, _ string, status state.Status, message, _ string) error {
				trace = append(trace, string(status)+":"+message)
				return nil
			},
			AfterSkip: func() { trace = append(trace, "after skip") }, AfterExecute: func() { trace = append(trace, "after execute") },
		})
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"running:", "execute", "after execute", "success:"}
		if ready {
			want = []string{"skipped:already done", "after skip"}
		}
		if result.Skipped != ready || !reflect.DeepEqual(trace, want) {
			t.Fatalf("result=%+v trace=%v want=%v", result, trace, want)
		}
	}
}

func TestRunPreservesOperationAndObserverFailure(t *testing.T) {
	operationErr, observerErr := errors.New("operation"), errors.New("persistence")
	var trace []string
	result, err := Run(context.Background(), Step{Key: "step", Name: "operation", Execute: func(context.Context) error { trace = append(trace, "execute"); return operationErr }}, Options{
		Observe: func(_ context.Context, _, _ string, status state.Status, _, _ string) error {
			trace = append(trace, string(status))
			if status == state.StatusFailed {
				return observerErr
			}
			return nil
		},
		OnFailure: func() { trace = append(trace, "snapshot") },
	})
	var stepErr *deployment.StepError
	if !result.OperationFailed || !errors.Is(err, operationErr) || !errors.Is(err, observerErr) || !errors.As(err, &stepErr) || stepErr.StepKey != "step" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if want := []string{"running", "execute", "snapshot", "failed"}; !reflect.DeepEqual(trace, want) {
		t.Fatalf("trace=%v", trace)
	}
}

func TestRunCancellationAndLeaveRunning(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := Run(ctx, Step{Key: "cancel", Name: "cancel", Execute: func(ctx context.Context) error { return ctx.Err() }}, Options{})
	if !result.OperationFailed || !errors.Is(err, context.Canceled) {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	var events []state.Status
	_, err = Run(context.Background(), Step{Key: "wait", Name: "wait", Execute: func(context.Context) error { return nil }}, Options{LeaveRunning: true, Observe: func(_ context.Context, _, _ string, status state.Status, _, _ string) error {
		events = append(events, status)
		return nil
	}})
	if err != nil || !reflect.DeepEqual(events, []state.Status{state.StatusRunning}) {
		t.Fatalf("events=%v err=%v", events, err)
	}
}

func TestRunObserverFailuresRespectMutationBoundaries(t *testing.T) {
	observerErr := errors.New("persistence failed")
	for _, scenario := range []struct {
		name   string
		ready  bool
		failAt state.Status
		want   []string
	}{
		{name: "skip", ready: true, failAt: state.StatusSkipped, want: []string{"skipped"}},
		{name: "running", failAt: state.StatusRunning, want: []string{"running"}},
		{name: "success", failAt: state.StatusSuccess, want: []string{"running", "execute", "after execute", "success"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var trace []string
			_, err := Run(context.Background(), Step{Key: "step", Name: "operation", Execute: func(context.Context) error { trace = append(trace, "execute"); return nil }}, Options{
				Ready:     scenario.ready,
				AfterSkip: func() { trace = append(trace, "after skip") }, AfterExecute: func() { trace = append(trace, "after execute") },
				Observe: func(_ context.Context, _, _ string, status state.Status, _, _ string) error {
					trace = append(trace, string(status))
					if status == scenario.failAt {
						return observerErr
					}
					return nil
				},
			})
			if !errors.Is(err, observerErr) || !reflect.DeepEqual(trace, scenario.want) {
				t.Fatalf("trace=%v err=%v", trace, err)
			}
		})
	}
}
