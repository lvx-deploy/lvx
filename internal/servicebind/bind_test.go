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

package servicebind

import (
	"testing"

	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func testImageAssets() (types.ProjectAssets, string) {
	imgID := "img-test1234"
	assets := types.ProjectAssets{
		Images: []plan.Image{{
			Component:    plan.ComponentIDName("img-test1234", "test-image"),
			ModelID:      "mdl-abc12345",
			InstanceType: "g5.xlarge",
			Resolved: &plan.ImageResolution{
				Fingerprint: "sha256:abc",
			},
		}},
		StateImages: []state.Image{{
			Component: state.ComponentID(imgID),
			Status:    state.ImageStatusReady,
			Build: state.ImageBuild{
				Destination: state.ImageDestination{
					AMIID:               "ami-0123456789abcdef0",
					Fingerprint:         "sha256:abc",
					ContainerPort:       8000,
					ListenPort:          8080,
					ContainerHealthPath: "/health",
					LaunchCommand:       "docker start lvx-srv",
				},
			},
		}},
	}
	return assets, imgID
}

func TestBindServiceAssets_HappyPath(t *testing.T) {
	assets, imgID := testImageAssets()
	srv := types.Service{
		Plan: types.ServiceConfig{
			Name:         "api",
			ImageID:      imgID,
			InstanceType: "g5.2xlarge",
			Scaling:      plan.ServiceScaling{MinInstances: 1, MaxInstances: 1},
		},
	}

	out, err := BindServiceAssets(srv, assets)
	if err != nil {
		t.Fatalf("BindServiceAssets: %v", err)
	}
	if out.BoundImage.AMIID != "ami-0123456789abcdef0" {
		t.Errorf("AMI = %q", out.BoundImage.AMIID)
	}
	if out.BoundImage.InstanceType != "g5.2xlarge" {
		t.Errorf("fleet instance type = %q, want g5.2xlarge (distinct from image build type)", out.BoundImage.InstanceType)
	}
	if out.BoundImage.ListenPort != 8080 || out.BoundImage.ContainerPort != 8000 {
		t.Errorf("ports listen=%d container=%d", out.BoundImage.ListenPort, out.BoundImage.ContainerPort)
	}
	if out.Plan.Scaling.MinInstances != 1 || out.Plan.Scaling.MaxInstances != 1 {
		t.Errorf("scaling defaults = %+v", out.Plan.Scaling)
	}
}

func TestBindServiceAssets_PreservesScaleToZero(t *testing.T) {
	assets, imgID := testImageAssets()
	srv := types.Service{
		Plan: types.ServiceConfig{
			Name:         "api",
			ImageID:      imgID,
			InstanceType: "g5.xlarge",
			Scaling:      plan.ServiceScaling{MinInstances: 0, MaxInstances: 0},
		},
	}
	out, err := BindServiceAssets(srv, assets)
	if err != nil {
		t.Fatalf("BindServiceAssets: %v", err)
	}
	if out.Plan.Scaling.MinInstances != 0 || out.Plan.Scaling.MaxInstances != 0 {
		t.Fatalf("scaling = %+v, want 0/0", out.Plan.Scaling)
	}
}

func TestBindServiceAssets_MissingImage(t *testing.T) {
	srv := types.Service{Plan: types.ServiceConfig{Name: "api", ImageID: "img-missing"}}
	_, err := BindServiceAssets(srv, types.ProjectAssets{})
	if err == nil {
		t.Fatal("expected error for missing image")
	}
}

func TestBindServiceAssets_DeletingServiceDoesNotNeedDeletedImage(t *testing.T) {
	srv := types.Service{OnDeploy: common.ActionDelete, Plan: types.ServiceConfig{Name: "api", ImageID: "img-missing"}}
	if _, err := BindServiceAssets(srv, types.ProjectAssets{}); err != nil {
		t.Fatalf("service deletion must not require its image: %v", err)
	}
}

func TestBindServiceAssets_MissingImageID(t *testing.T) {
	srv := types.Service{Plan: types.ServiceConfig{Name: "api"}}
	_, err := BindServiceAssets(srv, types.ProjectAssets{})
	if err == nil {
		t.Fatal("expected error for empty image_id")
	}
}

func TestBindServiceAssets_MissingInstanceType(t *testing.T) {
	assets, imgID := testImageAssets()
	srv := types.Service{Plan: types.ServiceConfig{Name: "api", ImageID: imgID}}
	_, err := BindServiceAssets(srv, assets)
	if err == nil {
		t.Fatal("expected error for empty instance type")
	}
}

func TestBindServiceAssets_ImageWithoutResolved(t *testing.T) {
	assets, imgID := testImageAssets()
	assets.Images[0].Resolved = nil
	srv := types.Service{Plan: types.ServiceConfig{Name: "api", ImageID: imgID, InstanceType: "g5.xlarge"}}

	_, err := BindServiceAssets(srv, assets)
	if err == nil {
		t.Fatal("expected error for image without resolved metadata")
	}
}
