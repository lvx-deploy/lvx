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

package preflight

import (
	"strings"
	"testing"

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/lvxauth/build"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestBuildPreflightContext_FoundationCreate(t *testing.T) {
	t.Parallel()

	enabled := true
	planPrj := plan.Project{
		ID: "prj-test1234",
		Provider: plan.Provider{
			AWS: &plan.ProviderAWS{Region: "us-west-2"},
		},
		Network: plan.Network{
			Foundation: plan.NetworkFoundation{
				OnDeploy: common.ActionCreate,
				Enabled:  &enabled,
				Cidr:     plan.DefaultNetworkCIDR,
			},
		},
	}

	pc, err := buildPreflightContext(planPrj, state.Project{ID: "prj-test1234"}, cloudbootstrap.BootstrapBinding{}, "", nil)
	if err != nil {
		t.Fatalf("buildPreflightContext: %v", err)
	}
	if !pc.HasPendingDeployWork {
		t.Fatal("expected pending deploy work")
	}
}

func TestBuildPreflightContext_DetectsObservedHuggingFaceCredential(t *testing.T) {
	t.Parallel()

	planPrj := plan.Project{
		ID:       "prj-test1234",
		Provider: plan.Provider{AWS: &plan.ProviderAWS{Region: "us-west-2"}},
	}
	statePrj := state.Project{
		ID: "prj-test1234",
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{Secrets: state.ProviderSecrets{
			HuggingFace: state.HuggingFaceSecret{CredentialsSecretARN: "arn:hf"},
		}}},
	}

	pc, err := buildPreflightContext(planPrj, statePrj, cloudbootstrap.BootstrapBinding{}, "", nil)
	if err != nil {
		t.Fatalf("buildPreflightContext: %v", err)
	}
	if !pc.HuggingFaceConfigured || pc.HuggingFaceSecretARN != "arn:hf" || planPrj.Credentials.HuggingFace.Configured() {
		t.Fatalf("context = %+v, expected observed secret without changing plan intent", pc)
	}
}

func TestNeedsHuggingFaceCredentialCheck_IncludesRefresh(t *testing.T) {
	t.Parallel()

	if !needsHuggingFaceCredentialCheck(preflightContext{HuggingFaceCredentialAction: common.ActionUpdate}) {
		t.Fatal("Hugging Face UPDATE must require a token preflight check")
	}
}

func TestAuthSidecarPreflight(t *testing.T) {
	images := []plan.Image{{Resolved: &plan.ImageResolution{Architecture: "x86_64"}}}
	if got := checkLvxAuth(images); got.Status != "OK" {
		t.Fatalf("valid sidecar: %+v", got)
	}
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	got := checkLvxAuth(images)
	if build.Embedded {
		if got.Status != "OK" || !strings.Contains(got.Detail, "embedded") {
			t.Fatalf("packaged sidecar without Go: %+v", got)
		}
	} else if got.Status != "FAIL" || !strings.Contains(got.Fix, "Install Go") {
		t.Fatalf("development build without Go: %+v", got)
	}
	images[0].Resolved.Architecture = "unknown"
	if got := checkLvxAuth(images); got.Status != "FAIL" || !strings.Contains(got.Detail, "architecture") {
		t.Fatalf("invalid image target: %+v", got)
	}
}
