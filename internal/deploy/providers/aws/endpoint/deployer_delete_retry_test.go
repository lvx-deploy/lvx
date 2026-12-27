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
	"testing"

	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
)

func TestDelete_RerunsIdempotentStepsAfterPartialFailure(t *testing.T) {
	d := NewDeployer(fakeEndpointProvider{}, types.Endpoint{ID: "ept-test01"}, types.Service{})
	listenerCalls := 0
	certificateCalls := 0
	failCertificate := true
	d.deleteStepsFn = func() []deployStep {
		return []deployStep{
			{
				key:  types.StepAWSEndpointListenerRuleDelete,
				name: "Delete listener rule",
				fn: func(context.Context) error {
					listenerCalls++
					return nil // an already-absent rule is a successful idempotent retry
				},
			},
			{
				key:  types.StepAWSEndpointCertificateRelease,
				name: "Release certificate",
				fn: func(context.Context) error {
					certificateCalls++
					if failCertificate {
						failCertificate = false
						return errors.New("certificate still attached")
					}
					return nil
				},
			},
		}
	}
	d.SetDeployStepObserver(func(deploymeta.StepEvent) error { return nil })

	if err := d.Delete(context.Background(), nil); err == nil {
		t.Fatal("first delete should fail during certificate release")
	}
	if err := d.Delete(context.Background(), nil); err != nil {
		t.Fatalf("retry delete: %v", err)
	}
	if listenerCalls != 2 || certificateCalls != 2 {
		t.Fatalf("delete calls listener=%d certificate=%d, want both steps deliberately rerun", listenerCalls, certificateCalls)
	}
}
