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
	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
	"reflect"
	"testing"
)

func TestCreateRunnerRetainsSubstepEventsAndSkip(t *testing.T) {
	d := &Deployer{}
	d.auditNetworkFn = func(context.Context) (*AuditResult, error) {
		return &AuditResult{StepReadiness: map[string]bool{types.StepAWSCreateVPC: true, types.StepAWSCreateIGW: false}}, nil
	}
	var trace []string
	d.SetDeployStepObserver(func(_ context.Context, event deployment.StepEvent) error {
		trace = append(trace, string(event.Status)+":"+event.StepName)
		return nil
	})
	steps := []deployStep{
		{key: types.StepAWSCreateVPC, name: "Create VPC", fn: func(context.Context) error { t.Fatal("satisfied step executed"); return nil }},
		{key: types.StepAWSCreateIGW, name: "Create Internet Gateway", fn: func(context.Context) error { trace = append(trace, "execute"); return nil }},
	}
	if err := d.runCreateSteps(context.Background(), steps); err != nil {
		t.Fatal(err)
	}
	want := []string{"skipped:Create VPC", "running:Create Internet Gateway", "running:Attach Internet Gateway to VPC", "execute", "success:Create Internet Gateway"}
	if !reflect.DeepEqual(trace, want) {
		t.Fatalf("trace=%v want=%v", trace, want)
	}
}

func TestDeleteRunnerPreservesMutationAndObserverErrors(t *testing.T) {
	operationErr, observerErr := errors.New("delete failed"), errors.New("journal failed")
	d := &Deployer{}
	d.SetDeployStepObserver(func(_ context.Context, event deployment.StepEvent) error {
		if event.Status == state.StatusFailed {
			return observerErr
		}
		return nil
	})
	step := deleteStep{Key: types.StepAWSDeleteALB, Name: "Delete load balancer", Fn: func(context.Context) error { return operationErr }}
	err := d.runDeleteSteps(context.Background(), []deleteStep{step}, &AuditResult{StepReadiness: map[string]bool{step.Key: false}})
	var stepErr *deployment.StepError
	if !errors.Is(err, operationErr) || !errors.Is(err, observerErr) || !errors.As(err, &stepErr) || stepErr.Err != operationErr {
		t.Fatalf("err=%v step=%+v", err, stepErr)
	}
}
