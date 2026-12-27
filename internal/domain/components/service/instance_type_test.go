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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/command"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/instance"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestValidateFleetInstanceForImage_CompatibleFleet(t *testing.T) {
	img := nvidiaImage("x86_64")
	choice := instance.Choice{
		Type:         "g6.xlarge",
		Architecture: "x86_64",
		Accelerator:  plan.ImageAcceleratorNVIDIA,
		GPU:          &plan.ImageGPU{InstanceType: "g6.xlarge", Count: 1, MemoryMiB: 22888},
	}
	if err := validateFleetInstanceForImage(context.Background(), img, choice, inferencepolicy.ActionCreate, "Service api", ""); err != nil {
		t.Fatal(err)
	}
}

func TestValidateFleetInstanceForImage_ArchitectureMismatch(t *testing.T) {
	img := nvidiaImage("x86_64")
	choice := instance.Choice{Type: "g5.xlarge", Architecture: "arm64", Accelerator: plan.ImageAcceleratorNVIDIA}
	err := validateFleetInstanceForImage(context.Background(), img, choice, inferencepolicy.ActionCreate, "Service api", "")
	if err == nil || !strings.Contains(err.Error(), "not eligible for services") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateFleetInstanceForImage_NonNVIDIAFleet(t *testing.T) {
	img := nvidiaImage("x86_64")
	choice := instance.Choice{Type: "c7i.large", Architecture: "x86_64"}
	err := validateFleetInstanceForImage(context.Background(), img, choice, inferencepolicy.ActionCreate, "Service api", "")
	if err == nil || !strings.Contains(err.Error(), "not eligible for services") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateFleetInstanceForImage_MissingImageArchitecture(t *testing.T) {
	img := nvidiaImage("")
	img.Resolved.Architecture = ""
	err := validateFleetInstanceForImage(context.Background(), img, instance.Choice{Type: "g5.xlarge", Architecture: "x86_64", Accelerator: plan.ImageAcceleratorNVIDIA}, inferencepolicy.ActionCreate, "Service api", "")
	if err == nil || !strings.Contains(err.Error(), "not eligible for services") {
		t.Fatalf("err = %v", err)
	}
}

func TestAddNew_ResolvesFleetInstanceType(t *testing.T) {
	t.Setenv(defaults.E2EStubEC2OfferingsEnv, "1")
	project := projectWithNVIDIAImage()
	min, max := 1, 1
	addOpts := &ServiceAddOptions{
		Image:        "img-1",
		InstanceType: "g6.xlarge",
		ScalingOptions: command.ScalingOptions{
			MinInstances: &min,
			MaxInstances: &max,
		},
	}
	srvAny, err := (&adder{}).AddNew(context.Background(), addOpts, project)
	if err != nil {
		t.Fatal(err)
	}
	srv := srvAny
	if srv.Plan.InstanceType != "g6.xlarge" || srv.Plan.GPU == nil || srv.Plan.GPU.Count != 1 || srv.Plan.Architecture != "x86_64" || srv.Plan.Accelerator != plan.ImageAcceleratorNVIDIA {
		t.Fatalf("plan = %+v", srv.Plan)
	}
}

func TestAddNew_RejectsNonNVIDIAFleet(t *testing.T) {
	t.Setenv(defaults.E2EStubEC2OfferingsEnv, "1")
	project := projectWithNVIDIAImage()
	min, max := 1, 1
	addOpts := &ServiceAddOptions{
		Image:        "img-1",
		InstanceType: "c7i.large",
		ScalingOptions: command.ScalingOptions{
			MinInstances: &min,
			MaxInstances: &max,
		},
	}
	_, err := (&adder{}).AddNew(context.Background(), addOpts, project)
	if err == nil || !strings.Contains(err.Error(), "not eligible for services") {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdateComponent_BlocksInstanceTypeChangeWhenDeployed(t *testing.T) {
	t.Setenv(defaults.E2EStubEC2OfferingsEnv, "1")
	chdirServiceFixtures(t)
	u := &updater{}
	srv := types.Service{
		ID: "srv-live",
		Plan: types.ServiceConfig{
			ImageID:      "img-1",
			InstanceType: "g5.xlarge",
			GPU:          &plan.ImageGPU{InstanceType: "g5.xlarge", Count: 1, MemoryMiB: 22888, VCPU: 4},
		},
		State: types.ServiceState{Status: state.ServiceStatusActive},
	}
	_, err := u.UpdateComponent(context.Background(), &srv, &ServiceEditOptions{InstanceTypeSet: true, InstanceType: "g5.12xlarge"})
	if err == nil || !strings.Contains(err.Error(), "cannot be changed") {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdateComponent_AllowsSameInstanceTypeWhenDeployed(t *testing.T) {
	t.Setenv(defaults.E2EStubEC2OfferingsEnv, "1")
	chdirServiceFixtures(t)
	u := &updater{}
	srv := types.Service{
		ID: "srv-live",
		Plan: types.ServiceConfig{
			ImageID:      "img-1",
			InstanceType: "g5.xlarge",
			GPU:          &plan.ImageGPU{InstanceType: "g5.xlarge", Count: 1, MemoryMiB: 22888, VCPU: 4},
		},
		State: types.ServiceState{Status: state.ServiceStatusActive},
	}
	updated, err := u.UpdateComponent(context.Background(), &srv, &ServiceEditOptions{InstanceTypeSet: true, InstanceType: "g5.xlarge"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Plan.InstanceType != "g5.xlarge" {
		t.Fatalf("instance type changed: %+v", updated.Plan)
	}
}

func nvidiaImage(arch string) *plan.Image {
	return &plan.Image{
		Component:    plan.ComponentIDName("img-1", "bundle"),
		InstanceType: "g5.xlarge",
		Resolved: &plan.ImageResolution{
			Architecture: arch,
			Accelerator:  plan.ImageAcceleratorNVIDIA,
			Runtime:      plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM},
			GPU:          &plan.ImageGPU{InstanceType: "g5.xlarge", Model: "A10G", Count: 1, MemoryMiB: 22888, VCPU: 4},
		},
	}
}

func projectWithNVIDIAImage() *types.Project {
	return &types.Project{
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-2"}},
		Assets: types.ProjectAssets{
			Images: []plan.Image{*nvidiaImage("x86_64")},
		},
	}
}

func chdirServiceFixtures(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	planBody := `id: prj-test1234
provider:
  aws:
    region: us-west-2
network:
  foundation:
    cidr: 10.0.0.0/16
    zone_count: 2
  edge:
    enabled: true
    waf:
      rate_limit_per_5_min: 2000
images:
  - id: img-1
    name: bundle
    instance_type: g5.xlarge
    model_id: mdl-1
    resolved:
      architecture: x86_64
      accelerator: nvidia
      fingerprint: sha256:test
      runtime:
        type: vllm
services:
  - id: srv-live
    image_id: img-1
    instance_type: g5.xlarge
    gpu:
      instance_type: g5.xlarge
      count: 1
      memory_mib: 22888
      vcpu: 4
`
	stateBody := `id: prj-test1234
services:
  - id: srv-live
    status: ACTIVE
images:
  - id: img-1
    status: READY
`
	if err := os.WriteFile(filepath.Join(dir, defaults.PlanFileName), []byte(planBody), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, defaults.StateFileName), []byte(stateBody), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateComponent_RejectsMultiGPUInstanceBeforeDeploy(t *testing.T) {
	t.Setenv(defaults.E2EStubEC2OfferingsEnv, "1")
	chdirServiceFixtures(t)
	u := &updater{}
	srv := types.Service{
		ID: "srv-live",
		Plan: types.ServiceConfig{
			ImageID:      "img-1",
			InstanceType: "g5.xlarge",
			GPU:          &plan.ImageGPU{InstanceType: "g5.xlarge", Count: 1, MemoryMiB: 22888, VCPU: 4},
		},
	}
	updated, err := u.UpdateComponent(context.Background(), &srv, &ServiceEditOptions{InstanceTypeSet: true, InstanceType: "g5.12xlarge"})
	if err == nil || updated != nil || !strings.Contains(err.Error(), "not eligible for services") {
		t.Fatalf("updated=%v err=%v", updated, err)
	}
}
