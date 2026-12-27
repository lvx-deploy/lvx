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

package ec2quota

import (
	"strings"
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestEvaluate_threeG4dnBuilds(t *testing.T) {
	t.Parallel()

	in := DemandInput{
		Region: "us-west-2",
		ImagesToBuild: []plantypes.Image{
			g4dnImage("img-a"),
			g4dnImage("img-b"),
			g4dnImage("img-c"),
		},
		AppliedByFamily: map[Family]int{FamilyGVT: 0},
	}
	gvt := resultForFamily(t, EvaluateDemand(in), FamilyGVT)
	if gvt == nil {
		t.Fatal("expected G and VT result")
	}
	if gvt.Needed != 12 {
		t.Fatalf("Needed = %d, want 12", gvt.Needed)
	}
	if !gvt.Short {
		t.Fatal("expected shortfall")
	}
	if resultForFamily(t, EvaluateDemand(in), FamilyStandard) != nil {
		t.Fatal("expected no Standard result")
	}
}

func TestEvaluate_buildsPlusModelStaging(t *testing.T) {
	t.Parallel()

	in := DemandInput{
		Region: "us-west-2",
		ImagesToBuild: []plantypes.Image{
			g4dnImage("img-a"),
			g4dnImage("img-b"),
			g4dnImage("img-c"),
		},
		ModelStaging: ModelStagingInput{NeedsWorkerCreate: true},
		AppliedByFamily: map[Family]int{
			FamilyGVT:      0,
			FamilyStandard: 0,
		},
	}
	gvt := resultForFamily(t, EvaluateDemand(in), FamilyGVT)
	std := resultForFamily(t, EvaluateDemand(in), FamilyStandard)
	if gvt == nil || gvt.Needed != 12 {
		t.Fatalf("G and VT = %+v, want needed 12", gvt)
	}
	if std == nil || std.Needed != 16 {
		t.Fatalf("Standard = %+v, want needed 16", std)
	}
}

func TestEvaluate_usagePlusBuilds(t *testing.T) {
	t.Parallel()

	in := DemandInput{
		Region: "us-west-2",
		ImagesToBuild: []plantypes.Image{
			g4dnImage("img-a"),
			g4dnImage("img-b"),
			g4dnImage("img-c"),
		},
		UsageByFamily:   map[Family]int{FamilyGVT: 4},
		AppliedByFamily: map[Family]int{FamilyGVT: 8},
	}
	gvt := resultForFamily(t, EvaluateDemand(in), FamilyGVT)
	if gvt.Needed != 16 {
		t.Fatalf("Needed = %d, want 16", gvt.Needed)
	}
}

func TestEvaluate_buildsAndServiceDoNotStackPeak(t *testing.T) {
	t.Parallel()

	in := DemandInput{
		Region: "us-west-2",
		ImagesToBuild: []plantypes.Image{
			g4dnImage("img-a"),
			g4dnImage("img-b"),
			g4dnImage("img-c"),
		},
		ServicesToCreate: []types.Service{serviceWithImage("srv-1", "api", "img-srv", 1, 1)},
		PlanImagesByID: map[string]plantypes.Image{
			"img-srv": g4dnImage("img-srv"),
		},
		AppliedByFamily: map[Family]int{FamilyGVT: 0},
	}
	gvt := resultForFamily(t, EvaluateDemand(in), FamilyGVT)
	if gvt.Needed != 12 {
		t.Fatalf("Needed = %d, want 12 (build peak, not build+service)", gvt.Needed)
	}
}

func TestEvaluate_twoScaledServices(t *testing.T) {
	t.Parallel()

	in := DemandInput{
		Region: "us-west-2",
		ServicesToCreate: []types.Service{
			serviceWithImage("srv-a", "a", "img-a", 2, 2),
			serviceWithImage("srv-b", "b", "img-b", 2, 2),
		},
		PlanImagesByID: map[string]plantypes.Image{
			"img-a": g4dnImage("img-a"),
			"img-b": g4dnImage("img-b"),
		},
		AppliedByFamily: map[Family]int{FamilyGVT: 0},
	}
	gvt := resultForFamily(t, EvaluateDemand(in), FamilyGVT)
	if gvt.Needed != 16 {
		t.Fatalf("Needed = %d, want 16", gvt.Needed)
	}
}

func TestEvaluate_serviceUpdateAddsOnlyDelta(t *testing.T) {
	t.Parallel()

	in := DemandInput{
		Region: "us-west-2",
		ServicesToUpdate: []types.Service{
			{
				ID: "srv-1",
				Plan: types.ServiceConfig{
					Name:         "api",
					ImageID:      "img-1",
					InstanceType: "g4dn.xlarge",
					GPU: &plantypes.ImageGPU{
						InstanceType: "g4dn.xlarge",
						VCPU:         4,
					},
					Scaling: plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 3},
				},
				State: types.ServiceState{
					ReconciledScaling: &state.ServiceReconciledScaling{MaxInstances: 1},
				},
			},
		},
		PlanImagesByID: map[string]plantypes.Image{
			"img-1": g4dnImage("img-1"),
		},
		UsageByFamily:   map[Family]int{FamilyGVT: 4},
		AppliedByFamily: map[Family]int{FamilyGVT: 8},
	}
	gvt := resultForFamily(t, EvaluateDemand(in), FamilyGVT)
	if gvt.Needed != 12 {
		t.Fatalf("Needed = %d, want 12 (4 running + 2 new instances)", gvt.Needed)
	}
}

func TestEvaluate_scaleToZeroServiceAdd(t *testing.T) {
	t.Parallel()

	in := DemandInput{
		Region: "us-west-2",
		ServicesToCreate: []types.Service{
			serviceWithImage("srv-1", "api", "img-1", 0, 0),
		},
		PlanImagesByID: map[string]plantypes.Image{
			"img-1": g4dnImage("img-1"),
		},
	}
	if len(EvaluateDemand(in)) != 0 {
		t.Fatal("expected no quota results for scale-to-zero service")
	}
}

func TestEvaluate_buildWorkerAlreadyRunning(t *testing.T) {
	t.Parallel()

	img := g4dnImage("img-a")
	in := DemandInput{
		Region:          "us-west-2",
		ImagesToBuild:   []plantypes.Image{img},
		UsageByFamily:   map[Family]int{FamilyGVT: 4},
		AppliedByFamily: map[Family]int{FamilyGVT: 4},
		StateImagesByID: map[string]state.Image{
			"img-a": {
				Build: state.ImageBuild{
					Worker: &common.StagingWorkerSnapshot{InstanceID: "i-abc"},
				},
			},
		},
	}
	gvt := resultForFamily(t, EvaluateDemand(in), FamilyGVT)
	if gvt.Needed != 4 {
		t.Fatalf("Needed = %d, want 4", gvt.Needed)
	}
	if gvt.Short {
		t.Fatal("expected no shortfall when usage matches applied")
	}
}

func TestEvaluate_modelStagingWorkerAlreadyRunning(t *testing.T) {
	t.Parallel()

	in := DemandInput{
		Region: "us-west-2",
		ModelStaging: ModelStagingInput{
			NeedsWorkerCreate: false,
			RunningWorker:     &common.StagingWorkerSnapshot{InstanceID: "i-staging"},
		},
	}
	if len(EvaluateDemand(in)) != 0 {
		t.Fatal("expected no staging add when worker already running")
	}
}

func TestEvaluate_c7iStandardFamily(t *testing.T) {
	t.Parallel()

	img := plantypes.Image{
		Component:    plantypes.Component{ID: "img-cpu"},
		InstanceType: "c7i.large",
		Resolved: &plantypes.ImageResolution{
			GPU: &plantypes.ImageGPU{InstanceType: "c7i.large", VCPU: 2},
		},
	}
	in := DemandInput{
		Region:          "us-west-2",
		ImagesToBuild:   []plantypes.Image{img},
		AppliedByFamily: map[Family]int{FamilyStandard: 0},
	}
	std := resultForFamily(t, EvaluateDemand(in), FamilyStandard)
	if std == nil || std.Family.QuotaCode() != quotaCodeStandard {
		t.Fatalf("Standard result = %+v", std)
	}
}

func TestEvaluate_p5Family(t *testing.T) {
	t.Parallel()

	img := plantypes.Image{
		Component:    plantypes.Component{ID: "img-p"},
		InstanceType: "p5.48xlarge",
		Resolved: &plantypes.ImageResolution{
			GPU: &plantypes.ImageGPU{InstanceType: "p5.48xlarge", VCPU: 192},
		},
	}
	in := DemandInput{
		Region:          "us-west-2",
		ImagesToBuild:   []plantypes.Image{img},
		AppliedByFamily: map[Family]int{FamilyP: 0},
	}
	p := resultForFamily(t, EvaluateDemand(in), FamilyP)
	if p == nil || p.Family.QuotaCode() != quotaCodeP {
		t.Fatalf("P result = %+v", p)
	}
	if resultForFamily(t, EvaluateDemand(in), FamilyGVT) != nil {
		t.Fatal("expected no G and VT result for p5")
	}
}

func TestEvaluate_inf2OutOfScope(t *testing.T) {
	t.Parallel()

	img := plantypes.Image{
		Component:    plantypes.Component{ID: "img-inf"},
		InstanceType: "inf2.xlarge",
		Resolved: &plantypes.ImageResolution{
			GPU: &plantypes.ImageGPU{InstanceType: "inf2.xlarge", VCPU: 8},
		},
	}
	in := DemandInput{
		Region:        "us-west-2",
		ImagesToBuild: []plantypes.Image{img},
	}
	if len(EvaluateDemand(in)) != 0 {
		t.Fatal("expected no result for unmapped inf2 family")
	}
}

func TestEvaluate_notShortWhenAppliedEqualsNeeded(t *testing.T) {
	t.Parallel()

	in := DemandInput{
		Region: "us-west-2",
		ImagesToBuild: []plantypes.Image{
			g4dnImage("img-a"),
			g4dnImage("img-b"),
			g4dnImage("img-c"),
		},
		AppliedByFamily: map[Family]int{FamilyGVT: 12},
	}
	gvt := resultForFamily(t, EvaluateDemand(in), FamilyGVT)
	if gvt.Short {
		t.Fatal("expected not short when applied equals needed")
	}
}

func TestEvaluate_incompleteLookup(t *testing.T) {
	t.Parallel()

	img := plantypes.Image{
		Component:    plantypes.Component{ID: "img-x"},
		InstanceType: "g4dn.xlarge",
	}
	in := DemandInput{
		Region:          "us-west-2",
		ImagesToBuild:   []plantypes.Image{img},
		AppliedByFamily: map[Family]int{FamilyGVT: 0},
		Lookup: func(string) (int, bool) {
			return 0, false
		},
	}
	gvt := resultForFamily(t, EvaluateDemand(in), FamilyGVT)
	if gvt == nil || !gvt.Incomplete {
		t.Fatalf("expected incomplete G and VT result, got %+v", gvt)
	}
	if gvt.Short {
		t.Fatal("incomplete family must not be short")
	}
}

func g4dnImage(id string) plantypes.Image {
	return plantypes.Image{
		Component:    plantypes.Component{ID: id},
		InstanceType: "g4dn.xlarge",
		Resolved: &plantypes.ImageResolution{
			GPU: &plantypes.ImageGPU{
				InstanceType: "g4dn.xlarge",
				VCPU:         4,
			},
		},
	}
}

func serviceWithImage(id, name, imageID string, min, max int) types.Service {
	return types.Service{
		ID: id,
		Plan: types.ServiceConfig{
			Name:         name,
			ImageID:      imageID,
			InstanceType: "g4dn.xlarge",
			GPU: &plantypes.ImageGPU{
				InstanceType: "g4dn.xlarge",
				VCPU:         4,
			},
			Scaling: plantypes.ServiceScaling{MinInstances: min, MaxInstances: max},
		},
	}
}

func resultForFamily(t *testing.T, results []FamilyResult, family Family) *FamilyResult {
	t.Helper()
	for i := range results {
		if results[i].Family == family {
			return &results[i]
		}
	}
	return nil
}

func TestEvaluateSelectedModelStagingWorker(t *testing.T) {
	in := DemandInput{Region: "us-west-2", ModelStaging: ModelStagingInput{NeedsWorkerCreate: true, InstanceType: "c7i.4xlarge"}, AppliedByFamily: map[Family]int{FamilyStandard: 16}}
	got := resultForFamily(t, EvaluateDemand(in), FamilyStandard)
	if got == nil || got.Needed != 16 || len(got.DetailLines) != 1 || !strings.Contains(got.DetailLines[0], "c7i.4xlarge") {
		t.Fatalf("staging quota = %+v", got)
	}
}

func TestEvaluateDiscoveredStagingWorkerUsesSnapshotVCPUs(t *testing.T) {
	in := DemandInput{Region: "us-west-2", ModelStaging: ModelStagingInput{NeedsWorkerCreate: true, InstanceType: "c6i.2xlarge", VCPUs: 8}, AppliedByFamily: map[Family]int{FamilyStandard: 8}}
	got := resultForFamily(t, EvaluateDemand(in), FamilyStandard)
	if got == nil || got.Needed != 8 || got.Short || got.Incomplete || !strings.Contains(got.DetailLines[0], "c6i.2xlarge") {
		t.Fatalf("staging quota = %+v", got)
	}
}
