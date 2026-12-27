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

package image

import (
	"context"
	"os"
	"testing"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
)

func TestMain(m *testing.M) { _ = os.Setenv("LVX_E2E_STUB_EC2_OFFERINGS", "1"); os.Exit(m.Run()) }
func projectInRegion(region string) *types.Project {
	return &types.Project{Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: region}}}
}
func TestUpdateComponent_NameOnlyKeepsInstance(t *testing.T) {
	name := "renamed"
	img := &plan.Image{Component: plan.Component{ID: "img-1", Name: "old"}}
	got, err := (&updater{}).UpdateComponent(context.Background(), img, &ImageEditOptions{BaseEditOptions: command.BaseEditOptions{Name: &name}})
	if err != nil {
		t.Fatal(err)
	}
	updated := got
	if updated.Name != name || updated.InstanceType != "" || updated.Resolved != nil {
		t.Fatalf("metadata edit resolved instance: %+v", img)
	}
}

func storageBytes(gib float64) int64 { return int64(gib * float64(gibibyte)) }
