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
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/ec2offer"
	"lvx-deploy/internal/instancepolicy"
	"lvx-deploy/internal/types"
	plantypes "lvx-deploy/internal/types/plan"
)

func TestMain(m *testing.M) {
	lookupRegionOfferings = func(context.Context, *types.Project) instancepolicy.Offerings {
		return instancepolicy.Offerings{
			Region:     "us-west-2",
			Types:      map[string]struct{}{ec2offer.DefaultGPU.Type: {}},
			Shapes:     []ec2offer.GPUShape{ec2offer.DefaultGPU},
			HaveShapes: true,
			Checked:    true,
		}
	}
	lookupProcessorArchitecture = func(context.Context, *types.Project, string) (string, error) {
		return "x86_64", nil
	}
	os.Exit(m.Run())
}

func TestResolveImageInstanceType_DefaultWhenOffered(t *testing.T) {
	buf := &bytes.Buffer{}
	ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(buf, buf))
	withGPUShapes(t, "us-west-2", []string{"g5.xlarge", "g6.xlarge"}, []ec2offer.GPUShape{
		ec2offer.DefaultGPU,
		{Type: "g6.xlarge", Manufacturer: "NVIDIA", GPUModel: "L4", GPUCount: 1, GPUMemoryMiB: 22888, VCPU: 4},
	})

	got, err := ResolveImage(ctx, projectInRegion("us-west-2"), "")
	if err != nil || got.Type != "g5.xlarge" || got.Jump != "" {
		t.Fatalf("got %#v err=%v", got, err)
	}
	if strings.Contains(buf.String(), "Using ") {
		t.Fatalf("output = %q", buf.String())
	}
}

func TestResolveImageInstanceType_SnapshotsOfferedDefault(t *testing.T) {
	withGPUShapes(t, "us-west-2", []string{"g5.xlarge", "g4dn.xlarge"}, []ec2offer.GPUShape{
		{Type: "g5.xlarge", Manufacturer: "NVIDIA", GPUModel: "A10G", GPUCount: 1, GPUMemoryMiB: 22888, VCPU: 4},
		{Type: "g4dn.xlarge", Manufacturer: "NVIDIA", GPUModel: "T4", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 4},
	})
	got, err := ResolveImage(context.Background(), projectInRegion("us-west-2"), "")
	if err != nil || got.Type != "g5.xlarge" || got.GPU == nil || got.GPU.InstanceType != "g5.xlarge" || got.GPU.Model != "A10G" || got.GPU.MemoryMiB != 22888 {
		t.Fatalf("got %#v err=%v", got, err)
	}
}

func TestResolveImageInstanceType_ClosestSingleGPU(t *testing.T) {
	buf := &bytes.Buffer{}
	ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(buf, buf))
	withGPUShapes(t, "us-west-1", []string{"g4dn.xlarge", "g4dn.2xlarge", "p5.48xlarge"}, []ec2offer.GPUShape{
		{Type: "g4dn.2xlarge", Manufacturer: "NVIDIA", GPUModel: "T4", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 8},
		{Type: "p5.48xlarge", Manufacturer: "NVIDIA", GPUModel: "H100", GPUCount: 8, GPUMemoryMiB: 81920, VCPU: 192},
		{Type: "g4dn.xlarge", Manufacturer: "NVIDIA", GPUModel: "T4", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 4},
	})

	got, err := ResolveImage(ctx, projectInRegion("us-west-1"), "")
	if err != nil || got.Type != "g4dn.xlarge" || got.Jump != "" {
		t.Fatalf("got %#v err=%v", got, err)
	}
	if got.GPU == nil || got.GPU.InstanceType != "g4dn.xlarge" || got.GPU.Model != "T4" || got.GPU.Count != 1 || got.GPU.MemoryMiB != 16384 || got.GPU.VCPU != 4 {
		t.Fatalf("gpu = %#v", got.GPU)
	}
	if !strings.Contains(buf.String(), "Using g4dn.xlarge (1× T4, 16 GiB) because g5.xlarge (1× A10G, 22 GiB) is not offered in us-west-1") {
		t.Fatalf("output = %q", buf.String())
	}
	if strings.Contains(buf.String(), "Fetching EC2 availability") {
		t.Fatalf("stubbed offerings should not print a fetch line:\n%s", buf.String())
	}
}

func TestResolveImageInstanceType_LargeJumpConfirms(t *testing.T) {
	buf := &bytes.Buffer{}
	ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(buf, buf))
	withGPUShapes(t, "us-west-1", []string{"p5.48xlarge"}, []ec2offer.GPUShape{
		{Type: "p5.48xlarge", Manufacturer: "NVIDIA", GPUModel: "H100", GPUCount: 8, GPUMemoryMiB: 81920, VCPU: 192},
	})

	got, err := ResolveImage(ctx, projectInRegion("us-west-1"), "")
	if err != nil || got.Type != "p5.48xlarge" {
		t.Fatalf("got %#v err=%v", got, err)
	}
	if !strings.Contains(got.Jump, "p5.48xlarge (8× H100, 640 GiB)") || !strings.Contains(got.Jump, "g5.xlarge is 1× A10G, 22 GiB") {
		t.Fatalf("jump = %q", got.Jump)
	}
	if !strings.Contains(got.JumpSkip, "--instance-type p5.48xlarge") {
		t.Fatalf("skip = %q", got.JumpSkip)
	}
	if strings.Contains(buf.String(), "Using ") {
		t.Fatalf("large jump should wait for confirm:\n%s", buf.String())
	}
}

func TestResolveImageInstanceType_ExplicitOfferedOutsideCatalog(t *testing.T) {
	withGPUShapes(t, "us-west-1", []string{"g4dn.xlarge"}, []ec2offer.GPUShape{
		{Type: "g4dn.xlarge", Manufacturer: "NVIDIA", GPUModel: "T4", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 4},
	})
	got, err := ResolveImage(context.Background(), projectInRegion("us-west-1"), "G4DN.xlarge")
	if err != nil || got.Type != "g4dn.xlarge" || got.Architecture != "x86_64" || got.Accelerator != plantypes.ImageAcceleratorNVIDIA {
		t.Fatalf("got %#v err=%v", got, err)
	}
}

func TestResolveImageInstanceType_ExplicitNonNVIDIAChoice(t *testing.T) {
	withOfferings(t, "us-west-1", []string{"c7i.large"}, true)
	choice, err := ResolveImage(context.Background(), projectInRegion("us-west-1"), "c7i.large")
	if err != nil {
		t.Fatal(err)
	}
	if choice.Accelerator != "" {
		t.Fatalf("non-NVIDIA offering marked NVIDIA: %+v", choice)
	}
}

func TestResolveImageInstanceType_UncheckedExplicitFailsArchitecture(t *testing.T) {
	withOfferings(t, "us-west-1", nil, false)
	_, err := ResolveImage(context.Background(), projectInRegion("us-west-1"), "g4dn.xlarge")
	if err == nil || !strings.Contains(err.Error(), "could not determine CPU architecture") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveImageOfferingsReportsLookupFailure(t *testing.T) {
	const region = "us-east-1"
	cause := errors.New("expired AWS session")
	offerings := instancepolicy.Offerings{Region: region, LookupErr: cause}
	buf := &bytes.Buffer{}
	ctx := clioutput.WithPresenter(t.Context(), clioutput.NewTestConsolePresenter(buf, buf))
	_, err := ResolveImageOfferings(ctx, projectInRegion(region), "g5.xlarge", offerings)
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "g5.xlarge") ||
		!strings.Contains(err.Error(), region) || !strings.Contains(err.Error(), cause.Error()) {
		t.Fatalf("missing lookup details: %v", err)
	}
	if strings.Contains(buf.String(), "using g5.xlarge") {
		t.Fatalf("announced a failed selection: %q", buf.String())
	}
	choice, err := ResolveImageOfferings(ctx, projectInRegion(region), "", offerings)
	if err != nil || choice.GPU == nil || choice.Type != "g5.xlarge" || !strings.Contains(buf.String(), "using g5.xlarge") {
		t.Fatalf("implicit fallback: %+v, %v, %q", choice, err, buf.String())
	}
}

func TestResolveImageInstanceType_ExplicitMissing(t *testing.T) {
	withGPUShapes(t, "us-west-1", []string{"g4dn.xlarge", "p5.48xlarge"}, []ec2offer.GPUShape{
		{Type: "p5.48xlarge", Manufacturer: "NVIDIA", GPUModel: "H100", GPUCount: 8, GPUMemoryMiB: 81920, VCPU: 192},
		{Type: "g4dn.xlarge", Manufacturer: "NVIDIA", GPUModel: "T4", GPUCount: 1, GPUMemoryMiB: 16384, VCPU: 4},
	})
	_, err := ResolveImage(context.Background(), projectInRegion("us-west-1"), "g5.xlarge")
	if err == nil || !strings.Contains(err.Error(), "g5.xlarge is not offered in us-west-1") || !strings.Contains(err.Error(), "g4dn.xlarge (1× T4, 16 GiB)") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "p5.48xlarge") && strings.Index(err.Error(), "g4dn.xlarge") > strings.Index(err.Error(), "p5.48xlarge") {
		t.Fatalf("closest GPU should be listed first: %v", err)
	}
}

func TestResolveImageInstanceType_NoNVIDIA(t *testing.T) {
	withGPUShapes(t, "us-west-1", []string{"t3.micro"}, nil)
	_, err := ResolveImage(context.Background(), projectInRegion("us-west-1"), "")
	if err == nil || !strings.Contains(err.Error(), "No NVIDIA GPU instance type") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveImageInstanceType_ShapeLookupError(t *testing.T) {
	withOfferings(t, "us-west-1", []string{"g4dn.xlarge"}, true)
	prev := lookupGPUShapes
	lookupGPUShapes = func(context.Context, *types.Project, map[string]struct{}) ([]ec2offer.GPUShape, error) {
		return nil, fmt.Errorf("describe failed")
	}
	t.Cleanup(func() { lookupGPUShapes = prev })

	_, err := ResolveImage(context.Background(), projectInRegion("us-west-1"), "")
	if err == nil || !strings.Contains(err.Error(), "could not look up GPU instance types in us-west-1") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveImageInstanceType_UncheckedKeepsDefault(t *testing.T) {
	buf := &bytes.Buffer{}
	ctx := clioutput.WithPresenter(context.Background(), clioutput.NewTestConsolePresenter(buf, buf))
	withOfferings(t, "us-west-1", nil, false)

	got, err := ResolveImage(ctx, projectInRegion("us-west-1"), "")
	if err != nil || got.Type != "g5.xlarge" || got.Architecture != "x86_64" {
		t.Fatalf("got %#v err=%v", got, err)
	}
	if !strings.Contains(buf.String(), "Region availability was not checked in us-west-1; using g5.xlarge") {
		t.Fatalf("output = %q", buf.String())
	}
}

func withOfferings(t *testing.T, region string, ids []string, checked bool) {
	t.Helper()
	stubOfferings(t, region, ids, nil, false, checked)
}

func withGPUShapes(t *testing.T, region string, ids []string, shapes []ec2offer.GPUShape) {
	t.Helper()
	stubOfferings(t, region, ids, shapes, true, true)
}

func stubOfferings(t *testing.T, region string, ids []string, shapes []ec2offer.GPUShape, haveShapes, checked bool) {
	t.Helper()
	prev := lookupRegionOfferings
	set := map[string]struct{}{}
	for _, id := range ids {
		set[id] = struct{}{}
	}
	lookupRegionOfferings = func(context.Context, *types.Project) instancepolicy.Offerings {
		return instancepolicy.Offerings{
			Region:     region,
			Types:      set,
			Shapes:     shapes,
			HaveShapes: haveShapes,
			Checked:    checked,
		}
	}
	prevArch := lookupProcessorArchitecture
	lookupProcessorArchitecture = func(_ context.Context, _ *types.Project, instanceType string) (string, error) {
		if strings.HasPrefix(strings.ToLower(instanceType), "g5g") {
			return "arm64", nil
		}
		return "x86_64", nil
	}
	t.Cleanup(func() {
		lookupRegionOfferings = prev
		lookupProcessorArchitecture = prevArch
	})
}

func projectInRegion(region string) *types.Project {
	return &types.Project{Provider: plantypes.Provider{AWS: &plantypes.ProviderAWS{Region: region}}}
}
