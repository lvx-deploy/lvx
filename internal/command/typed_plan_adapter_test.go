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

package command

import (
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func testServiceAdapter() TypedPlanAdapter[types.Service] {
	return TypedPlanAdapter[types.Service]{
		Kind:           "service",
		RequiresDeploy: ServiceEditRequiresDeploy,
		Collection:     func(p *types.Project) *[]types.Service { return &p.Services },
		ID:             func(s types.Service) string { return s.ID }, Name: func(s types.Service) string { return s.Plan.Name },
		Action:    func(s types.Service) common.Action { return s.OnDeploy },
		SetAction: func(s *types.Service, action common.Action) { s.OnDeploy = action },
		Deployed:  func(p *types.Project, id string) bool { return serviceExistsInState(p.Services, id) },
	}
}

func TestTypedPlanAdapterServiceLifecycle(t *testing.T) {
	a := testServiceAdapter()
	p := &types.Project{}
	a.Add(p, types.Service{ID: "srv-abc", Plan: types.ServiceConfig{Name: "api"}})
	if p.Services[0].OnDeploy != common.ActionCreate {
		t.Fatal("add did not set create intent")
	}
	p.Services[0].State.Status = state.ServiceStatusActive
	updated := p.Services[0]
	updated.Plan.Name = "new-name"
	if err := a.Update(p, &updated, false); err != nil {
		t.Fatal(err)
	}
	if p.Services[0].OnDeploy != common.ActionCreate {
		t.Fatal("metadata edit changed intent")
	}
	if err := a.Update(p, &updated, true); err != nil {
		t.Fatal(err)
	}
	if p.Services[0].OnDeploy != common.ActionUpdate {
		t.Fatal("deployed edit did not set update intent")
	}
	removed, err := a.Delete(p, "srv-abc")
	if err != nil || removed || p.Services[0].OnDeploy != common.ActionDelete {
		t.Fatalf("delete removed=%v err=%v", removed, err)
	}
	restored, err := a.Restore(p, "srv-abc")
	if err != nil || !restored || p.Services[0].OnDeploy != "" {
		t.Fatalf("restore=%v err=%v", restored, err)
	}
}

func TestTypedPlanAdapterRejectsAmbiguousReference(t *testing.T) {
	a := testServiceAdapter()
	p := &types.Project{Services: []types.Service{{ID: "srv-abc"}, {ID: "srv-abd"}}}
	if _, err := a.Find(p, "srv-ab"); err == nil {
		t.Fatal("ambiguous prefix was accepted")
	}
	if len(p.Services) != 2 {
		t.Fatal("failed lookup mutated the collection")
	}
}
