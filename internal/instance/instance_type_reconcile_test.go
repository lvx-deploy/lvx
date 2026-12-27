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

package instance

import (
	"context"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

var (
	g4dnXL = ec2offer.GPUShape{Type: "g4dn.xlarge", Manufacturer: "NVIDIA", GPUModel: "T4", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 4}
	p548   = ec2offer.GPUShape{Type: "p5.48xlarge", Manufacturer: "NVIDIA", GPUModel: "H100", GPUCount: 8, GPUMemoryMiB: 81920, VCPU: 192}
	g5gXL  = ec2offer.GPUShape{Type: "g5g.xlarge", Manufacturer: "NVIDIA", GPUModel: "A10G", GPUCount: 1, GPUMemoryMiB: 22888, VCPU: 4}
	g6XL   = ec2offer.GPUShape{Type: "g6.xlarge", Manufacturer: "NVIDIA", GPUModel: "L4", GPUCount: 1, GPUMemoryMiB: 22888, VCPU: 4}
)

func testImageResolved(arch, bundle, fp string) *plan.ImageResolution {
	return &plan.ImageResolution{
		Architecture: arch,
		Accelerator:  plan.ImageAcceleratorNVIDIA,
		BundleName:   bundle,
		Fingerprint:  fp,
		GPU:          instancepolicy.GPUSnapshot(ec2offer.DefaultGPU),
	}
}

func offeringsWithoutG5(extraTypes ...string) instancepolicy.Offerings {
	types := map[string]struct{}{}
	for _, id := range extraTypes {
		types[id] = struct{}{}
	}
	return instancepolicy.Offerings{
		Region:  "us-west-1",
		Types:   types,
		Checked: true,
	}
}

func TestApplyUncheckedInstanceReconcile_G5OfferedNoChange(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component:    plan.ComponentIDName("img-1", "a"),
			InstanceType: ec2offer.DefaultGPU.Type,
			Resolved:     testImageResolved("x86_64", "bundle/x86_64", "sha256:abc"),
		}},
	}
	offerings := instancepolicy.Offerings{
		Region:  "us-west-1",
		Types:   map[string]struct{}{ec2offer.DefaultGPU.Type: {}},
		Checked: true,
	}
	got := instancepolicy.Reconcile(planProj, nil, offerings, nil)
	if got.Changed || len(got.Notices) != 0 || len(got.Warnings) != 0 {
		t.Fatalf("got %#v", got)
	}
}

func TestApplyUncheckedInstanceReconcile_ImageToG4dn(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component:    plan.Component{ID: "img-1", OnDeploy: common.ActionCreate},
			InstanceType: ec2offer.DefaultGPU.Type,
			Resolved:     testImageResolved("x86_64", "model/vllm/x86_64", "sha256:keep"),
		}},
	}
	shapes := []instancepolicy.Offering{{Shape: g4dnXL, Architecture: "x86_64"}}
	got := instancepolicy.Reconcile(planProj, nil, offeringsWithoutG5("g4dn.xlarge"), shapes)
	if !got.Changed || len(got.Notices) != 1 {
		t.Fatalf("got %#v", got)
	}
	img := planProj.Images[0]
	if img.InstanceType != "g4dn.xlarge" || img.OnDeploy != common.ActionCreate {
		t.Fatalf("image = %#v", img)
	}
	if img.Resolved.Architecture != "x86_64" || img.Resolved.BundleName != "model/vllm/x86_64" || img.Resolved.Fingerprint != "sha256:keep" {
		t.Fatalf("resolved = %#v", img.Resolved)
	}
	if img.Resolved.GPU == nil || img.Resolved.GPU.Model != "T4" || img.Resolved.GPU.MemoryMiB != 16384 {
		t.Fatalf("gpu = %#v", img.Resolved.GPU)
	}
	n := got.Notices[0]
	if n.Kind != "image" || n.ID != "img-1" || n.To != "g4dn.xlarge" || n.FromSummary != "1× A10G, 22 GiB" {
		t.Fatalf("notice = %#v", n)
	}
}

func TestApplyUncheckedInstanceReconcile_ServiceToG4dn(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component:    plan.ComponentID("img-1"),
			InstanceType: "g4dn.xlarge",
			Resolved:     testImageResolved("x86_64", "b", "fp"),
		}},
		Services: []plan.Service{{
			Component:    plan.ComponentID("srv-1"),
			ImageID:      "img-1",
			InstanceType: ec2offer.DefaultGPU.Type,
		}},
	}
	shapes := []instancepolicy.Offering{{Shape: g4dnXL, Architecture: "x86_64"}}
	got := instancepolicy.Reconcile(planProj, nil, offeringsWithoutG5("g4dn.xlarge"), shapes)
	if !got.Changed || len(got.Notices) != 1 || got.Notices[0].Kind != "service" {
		t.Fatalf("got %#v", got)
	}
	srv := planProj.Services[0]
	if srv.InstanceType != "g4dn.xlarge" || srv.GPU == nil || srv.GPU.Model != "T4" {
		t.Fatalf("service = %#v", srv)
	}
}

func TestApplyUncheckedInstanceReconcile_SkipsReadyOrBuildingImage(t *testing.T) {
	for _, st := range []state.ImageStatus{state.ImageStatusReady, state.ImageStatusBuilding} {
		planProj := &plan.Project{
			Images: []plan.Image{{
				Component:    plan.ComponentID("img-1"),
				InstanceType: ec2offer.DefaultGPU.Type,
				Resolved:     testImageResolved("x86_64", "b", "fp"),
			}},
		}
		stateProj := &state.Project{
			Images: []state.Image{{Component: state.ComponentID("img-1"), Status: st}},
		}
		shapes := []instancepolicy.Offering{{Shape: g4dnXL, Architecture: "x86_64"}}
		got := instancepolicy.Reconcile(planProj, stateProj, offeringsWithoutG5("g4dn.xlarge"), shapes)
		if got.Changed || planProj.Images[0].InstanceType != ec2offer.DefaultGPU.Type {
			t.Fatalf("status %s: got %#v image=%q", st, got, planProj.Images[0].InstanceType)
		}
	}
}

func TestApplyUncheckedInstanceReconcile_SkipsDeleteIntent(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component:    plan.Component{ID: "img-1", OnDeploy: common.ActionDelete},
			InstanceType: ec2offer.DefaultGPU.Type,
			Resolved:     testImageResolved("x86_64", "b", "fp"),
		}},
	}
	shapes := []instancepolicy.Offering{{Shape: g4dnXL, Architecture: "x86_64"}}
	got := instancepolicy.Reconcile(planProj, nil, offeringsWithoutG5("g4dn.xlarge"), shapes)
	if got.Changed {
		t.Fatalf("got %#v", got)
	}
}

func TestApplyUncheckedInstanceReconcile_SkipsActiveService(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component: plan.ComponentID("img-1"),
			Resolved:  testImageResolved("x86_64", "b", "fp"),
		}},
		Services: []plan.Service{{
			Component:    plan.ComponentID("srv-1"),
			ImageID:      "img-1",
			InstanceType: ec2offer.DefaultGPU.Type,
		}},
	}
	stateProj := &state.Project{
		Services: []state.Service{{Component: state.ComponentID("srv-1"), Status: state.ServiceStatusActive}},
	}
	shapes := []instancepolicy.Offering{{Shape: g4dnXL, Architecture: "x86_64"}}
	got := instancepolicy.Reconcile(planProj, stateProj, offeringsWithoutG5("g4dn.xlarge"), shapes)
	if got.Changed {
		t.Fatalf("got %#v", got)
	}
}

func TestApplyUncheckedInstanceReconcile_NonDefaultTypeUntouched(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component:    plan.ComponentID("img-1"),
			InstanceType: "g6.xlarge",
			Resolved:     testImageResolved("x86_64", "b", "fp"),
		}},
	}
	shapes := []instancepolicy.Offering{{Shape: g6XL, Architecture: "x86_64"}}
	got := instancepolicy.Reconcile(planProj, nil, offeringsWithoutG5(), shapes)
	if got.Changed || len(got.Warnings) != 0 {
		t.Fatalf("got %#v", got)
	}
}

func TestApplyUncheckedInstanceReconcile_FarJumpWarning(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component:    plan.ComponentID("img-1"),
			InstanceType: ec2offer.DefaultGPU.Type,
			Resolved:     testImageResolved("x86_64", "b", "fp"),
		}},
	}
	shapes := []instancepolicy.Offering{{Shape: p548, Architecture: "x86_64"}}
	got := instancepolicy.Reconcile(planProj, nil, offeringsWithoutG5("p5.48xlarge"), shapes)
	if got.Changed || len(got.Warnings) != 1 {
		t.Fatalf("got %#v", got)
	}
	w := got.Warnings[0]
	if w.Closest != "" || planProj.Images[0].InstanceType != ec2offer.DefaultGPU.Type {
		t.Fatalf("warning = %#v instance=%q", w, planProj.Images[0].InstanceType)
	}
	if line := clioutput.InstanceReconcileWarningLines([]instancepolicy.Warning{w})[0]; !strings.Contains(line, "no eligible single-NVIDIA-GPU x86_64 instance type") || strings.Contains(line, "p5.48xlarge") {
		t.Fatalf("warning line = %q", line)
	}
}

func TestApplyUncheckedInstanceReconcile_WrongArchWarning(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component:    plan.ComponentID("img-1"),
			InstanceType: ec2offer.DefaultGPU.Type,
			Resolved:     testImageResolved("x86_64", "b", "fp"),
		}},
	}
	shapes := []instancepolicy.Offering{{Shape: g5gXL, Architecture: "arm64"}}
	got := instancepolicy.Reconcile(planProj, nil, offeringsWithoutG5("g5g.xlarge"), shapes)
	if got.Changed || len(got.Warnings) != 1 {
		t.Fatalf("got %#v", got)
	}
	w := got.Warnings[0]
	if w.Closest != "" || w.ClosestArch != "" {
		t.Fatalf("warning = %#v", w)
	}
}

func TestApplyUncheckedInstanceReconcile_UncheckedOfferings(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component:    plan.ComponentID("img-1"),
			InstanceType: ec2offer.DefaultGPU.Type,
			Resolved:     testImageResolved("x86_64", "b", "fp"),
		}},
	}
	shapes := []instancepolicy.Offering{{Shape: g4dnXL, Architecture: "x86_64"}}
	got := instancepolicy.Reconcile(planProj, nil, instancepolicy.Offerings{Checked: false}, shapes)
	if got.Changed {
		t.Fatalf("got %#v", got)
	}
}

func TestApplyUncheckedInstanceReconcile_NilResolvedSkipped(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component:    plan.ComponentID("img-1"),
			InstanceType: ec2offer.DefaultGPU.Type,
		}},
	}
	shapes := []instancepolicy.Offering{{Shape: g4dnXL, Architecture: "x86_64"}}
	got := instancepolicy.Reconcile(planProj, nil, offeringsWithoutG5("g4dn.xlarge"), shapes)
	if got.Changed || len(got.Warnings) != 0 {
		t.Fatalf("got %#v", got)
	}
}

func TestApplyUncheckedInstanceReconcile_TwoImagesNoticeOrder(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{
			{
				Component:    plan.ComponentID("img-a"),
				InstanceType: ec2offer.DefaultGPU.Type,
				Resolved:     testImageResolved("x86_64", "b1", "fp1"),
			},
			{
				Component:    plan.ComponentID("img-b"),
				InstanceType: ec2offer.DefaultGPU.Type,
				Resolved:     testImageResolved("x86_64", "b2", "fp2"),
			},
		},
	}
	shapes := []instancepolicy.Offering{{Shape: g4dnXL, Architecture: "x86_64"}}
	got := instancepolicy.Reconcile(planProj, nil, offeringsWithoutG5("g4dn.xlarge"), shapes)
	if len(got.Notices) != 2 || got.Notices[0].ID != "img-a" || got.Notices[1].ID != "img-b" {
		t.Fatalf("notices = %#v", got.Notices)
	}
}

func TestApplyUncheckedInstanceReconcile_ShapesErrNoOp(t *testing.T) {
	planProj := &plan.Project{
		Images: []plan.Image{{
			Component:    plan.ComponentID("img-1"),
			InstanceType: ec2offer.DefaultGPU.Type,
			Resolved:     testImageResolved("x86_64", "b", "fp"),
		}},
	}
	offerings := offeringsWithoutG5("g4dn.xlarge")
	offerings.ShapesErr = errShapesStub
	got := instancepolicy.Reconcile(planProj, nil, offerings, nil)
	if got.Changed {
		t.Fatalf("got %#v", got)
	}
}

var errShapesStub = &shapesErrForTest{}

type shapesErrForTest struct{}

func (shapesErrForTest) Error() string { return "shapes unavailable" }

func TestReconcileUncheckedDefaults_UpdatesPlan(t *testing.T) {
	withGPUShapes(t, "us-west-1", []string{"g4dn.xlarge"}, []ec2offer.GPUShape{g4dnXL})
	planProj := &plan.Project{
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-1"}},
		Images: []plan.Image{{
			Component:    plan.ComponentID("img-1"),
			InstanceType: ec2offer.DefaultGPU.Type,
			Resolved:     testImageResolved("x86_64", "b", "fp"),
		}},
	}
	report, err := ReconcileDefaults(context.Background(), planProj, nil)
	if err != nil || !report.Changed || planProj.Images[0].InstanceType != "g4dn.xlarge" {
		t.Fatalf("changed=%v err=%v instance=%q", report.Changed, err, planProj.Images[0].InstanceType)
	}
}

func TestReconcileUncheckedDefaults_UncheckedOfferingsNoChange(t *testing.T) {
	prev := lookupRegionOfferings
	lookupRegionOfferings = func(context.Context, *types.Project) instancepolicy.Offerings {
		return instancepolicy.Offerings{Region: "us-west-1", Checked: false}
	}
	t.Cleanup(func() { lookupRegionOfferings = prev })

	planProj := &plan.Project{
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-1"}},
		Images: []plan.Image{{
			Component:    plan.ComponentID("img-1"),
			InstanceType: ec2offer.DefaultGPU.Type,
			Resolved:     testImageResolved("x86_64", "b", "fp"),
		}},
	}
	report, err := ReconcileDefaults(context.Background(), planProj, nil)
	if err != nil || report.Changed {
		t.Fatalf("changed=%v err=%v", report.Changed, err)
	}
}

func TestReconcileUncheckedDefaults_InfoUsesNameAndID(t *testing.T) {
	withGPUShapes(t, "us-west-1", []string{"g4dn.xlarge"}, []ec2offer.GPUShape{g4dnXL})
	planProj := &plan.Project{
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-1"}},
		Images: []plan.Image{{
			Component:    plan.ComponentIDName("img-1", "q-img"),
			InstanceType: ec2offer.DefaultGPU.Type,
			Resolved:     testImageResolved("x86_64", "b", "fp"),
		}},
	}
	report, err := ReconcileDefaults(context.Background(), planProj, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Infos) != 1 || !strings.Contains(report.Infos[0], "Updated image q-img (img-1) from g5.xlarge") {
		t.Fatalf("infos = %#v", report.Infos)
	}
}
