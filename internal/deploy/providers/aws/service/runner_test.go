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

package service

import (
	"context"
	"errors"
	deploymeta "lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"
	"testing"
)

func TestDeployFailureRetainsPreObserverSnapshotAndBothErrors(t *testing.T) {
	operationErr, observerErr := errors.New("mutation failed"), errors.New("journal failed")
	d := NewDeployer(fakeProvider{}, types.Service{ID: "srv-x", BoundImage: types.BoundImageSnapshot{AMIID: "ami-x", InstanceType: "g5.xlarge"}}, nil)
	key := types.StepAWSServiceIAMCreate
	d.auditServiceFn = func(context.Context) (*ServiceAuditResult, error) {
		return &ServiceAuditResult{StepReadiness: map[string]bool{key: false}}, nil
	}
	d.deployStepsFn = func(*deploymeta.NetworkDeployment) []deployStep {
		return []deployStep{{key: key, fn: func(context.Context) error { d.state.IAMRoleARN = "partial-role"; return operationErr }}}
	}
	d.SetDeployStepObserver(func(event deploymeta.StepEvent) error {
		if event.Status == state.StatusFailed {
			d.state.IAMRoleARN = "observer-changed"
			return observerErr
		}
		return nil
	})
	dep, err := d.Deploy(context.Background(), &deploymeta.NetworkDeployment{Region: "us-west-2", PublicSubnetIDs: []string{"subnet-x"}})
	if !errors.Is(err, operationErr) || !errors.Is(err, observerErr) {
		t.Fatalf("both errors must remain visible: %v", err)
	}
	if dep == nil || dep.Resources[types.ResourceKeyServiceIAMRole] != "partial-role" {
		t.Fatalf("partial snapshot=%+v", dep)
	}
}
