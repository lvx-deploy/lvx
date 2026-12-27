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

package endpoint

import (
	"context"
	"errors"
	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
	"reflect"
	"testing"
)

func TestDeployRunnerPreservesDNSWaitingWithoutFailure(t *testing.T) {
	d := NewDeployer(fakeEndpointProvider{}, types.Endpoint{ID: "ept-x"}, types.Service{})
	key := types.StepAWSEndpointCertificateWaitValidation
	instructions := &deploymeta.EndpointDNSInstructions{}
	d.auditEndpointFn = func(context.Context) (*EndpointAuditResult, error) {
		return &EndpointAuditResult{StepReadiness: map[string]bool{key: false}}, nil
	}
	d.deployStepsFn = func(*deploymeta.NetworkDeployment) []deployStep {
		return []deployStep{{key: key, fn: func(context.Context) error {
			d.state.DNSInstructions = instructions
			return &deploymeta.EndpointWaiting{WaitingOn: state.EndpointWaitingOnDNSValidation}
		}}}
	}
	var events []state.Status
	d.SetDeployStepObserver(func(event deploymeta.StepEvent) error { events = append(events, event.Status); return nil })
	dep, err := d.Deploy(context.Background(), &deploymeta.NetworkDeployment{Region: "us-west-2"})
	if err != nil || dep == nil || dep.Status != state.EndpointStatusWaiting || dep.WaitingOn != state.EndpointWaitingOnDNSValidation || dep.DNSInstructions != instructions {
		t.Fatalf("deployment=%+v err=%v", dep, err)
	}
	if want := []state.Status{state.StatusRunning, state.StatusRunning}; !reflect.DeepEqual(events, want) {
		t.Fatalf("events=%v", events)
	}
}

func TestDeleteRunnerReportsOperationAndJournalErrors(t *testing.T) {
	operationErr, observerErr := errors.New("delete failed"), errors.New("journal failed")
	d := NewDeployer(fakeEndpointProvider{}, types.Endpoint{ID: "ept-x"}, types.Service{})
	d.deleteStepsFn = func() []deployStep {
		return []deployStep{{key: types.StepAWSEndpointListenerRuleDelete, name: "Delete listener", fn: func(context.Context) error { return operationErr }}}
	}
	d.SetDeployStepObserver(func(event deploymeta.StepEvent) error {
		if event.Status == state.StatusFailed {
			return observerErr
		}
		return nil
	})
	err := d.Delete(context.Background(), nil)
	if !errors.Is(err, operationErr) || !errors.Is(err, observerErr) {
		t.Fatalf("err=%v", err)
	}
}
