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

package plan

import (
	"strings"
	"testing"

	"lvx-deploy/internal/clioutput"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// formatterSharedDocumentBody is the plan document body shared by lvx plan and the deploy
// plan preview (Plan Diff through contextual notes; excludes header chrome and deploy hints).
func formatterSharedDocumentBody(full string) string {
	start := strings.Index(full, "Plan Diff Summary")
	if start < 0 {
		start = strings.Index(full, "Order of Operations")
	}
	if start < 0 {
		return ""
	}
	rest := strings.TrimSpace(full[start:])
	if i := strings.Index(rest, "\n\nStarting Deployment"); i >= 0 {
		rest = strings.TrimSpace(rest[:i])
	}
	for _, suffix := range []string{
		"\n\nRun `lvx deploy` to apply these changes",
		"\n\nRun `lvx deploy` to deploy those changes to your cloud",
	} {
		if i := strings.Index(rest, suffix); i >= 0 {
			rest = strings.TrimSpace(rest[:i])
		}
	}
	return rest
}

func initShapeExecPlan(t *testing.T) *planner.ExecutionPlan {
	t.Helper()
	net := &types.Network{
		Plan: types.NetworkConfig{
			Foundation: types.NetworkFoundationConfig{
				OnDeploy:  common.ActionCreate,
				Enabled:   false,
				CIDR:      plantypes.DefaultNetworkCIDR,
				ZoneCount: plantypes.DefaultNetworkZoneCount,
			},
		},
	}
	planProj := &types.Project{
		ID:   "prj-test0001",
		Name: "lvx-test",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-2"},
		},
		Network: net,
		Credentials: plantypes.Credentials{
			DockerHub: plantypes.DockerHubCredentials{
				OnDeploy: common.ActionCreate,
				Username: "dockeruser",
			},
		},
	}
	execPlan, err := planner.BuildExecutionPlan(planProj, &types.Project{ID: planProj.ID}, planner.ExecutionPlanOptions{
		Mode: planner.PlanModeLocal,
	})
	if err != nil {
		t.Fatal(err)
	}
	return execPlan
}

func TestFormatter_DeployPreviewSharedBodyMatchesPlanCommand(t *testing.T) {
	execPlan := initShapeExecPlan(t)
	sty := stylesForGolden()

	planOut := NewFormatterFromExecutionPlan(execPlan, defaults.PlanFileName, defaults.StateFileName, false).
		WithEntryDiffs(true).
		WithStyles(sty).
		Format()
	deployOut := NewFormatterFromExecutionPlan(execPlan, defaults.PlanFileName, defaults.StateFileName, false).
		WithEntryDiffs(true).
		WithHideDeployHint().
		WithProductOnlyHeader().
		WithStyles(sty).
		Format()

	planBody := formatterSharedDocumentBody(planOut)
	deployBody := formatterSharedDocumentBody(deployOut)
	if planBody == "" || deployBody == "" {
		t.Fatalf("expected shared body in both outputs:\nplan=%q\ndeploy=%q", planOut, deployOut)
	}
	if planBody != deployBody {
		t.Fatalf("deploy preview body mismatch:\n--- plan ---\n%s\n--- deploy ---\n%s", planBody, deployBody)
	}
}

func TestFormatter_ImageBuildsStageAuthBinaries(t *testing.T) {
	project := &types.Project{ID: "prj-test", Name: "demo", Network: testPlanNetworkEdge(false)}
	for _, item := range []struct{ id, name string }{
		{"img-e4jnbp8j", "q1-img"}, {"img-04st8u0s", "q2-img"}, {"img-o2xnp5ik", "q3-img"},
	} {
		project.Assets.Images = append(project.Assets.Images, plantypes.Image{
			Component: plantypes.Component{ID: item.id, Name: item.name, OnDeploy: common.ActionCreate},
			ModelID:   "mdl-test", InstanceType: "g4dn.xlarge",
			Resolved: &plantypes.ImageResolution{
				Architecture: "x86_64", BundleName: "org/tiny/vllm@v0.32.0/x86_64",
				Model:   plantypes.ImageModelSnapshot{Ref: "org/tiny"},
				Runtime: plantypes.ImageRuntimeSnapshot{Type: plantypes.RuntimeTypeVLLM, Tag: "v0.32.0", Digest: "sha256:runtime"},
			},
		})
	}
	deployed := &types.Project{
		Network: testStateNetworkFoundationReady(),
		StateProvider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Storage: state.Storage{BucketName: "project-bucket"},
			Secrets: state.ProviderSecrets{DockerHub: state.DockerHubSecret{CredentialsSecretARN: "arn:aws:secretsmanager:us-west-1:123456789012:secret:dockerhub"}},
		}},
		Assets: types.ProjectAssets{StateModels: []state.Model{{
			Component: state.ComponentID("mdl-test"), Status: state.ModelStatusReady,
		}}},
	}
	deployed.Network.State.AWS.Foundation.AZCount = plantypes.DefaultNetworkZoneCount
	execPlan, err := planner.BuildExecutionPlan(project, deployed, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		verbose bool
	}{{"default", false}, {"verbose", true}} {
		t.Run(tc.name, func(t *testing.T) {
			out := NewFormatterFromExecutionPlan(execPlan, defaults.PlanFileName, defaults.StateFileName, tc.verbose).
				WithEntryDiffs(true).WithStyles(stylesForGolden()).Format()
			preview := NewFormatterFromExecutionPlan(execPlan, defaults.PlanFileName, defaults.StateFileName, tc.verbose).
				WithEntryDiffs(true).WithStyles(stylesForGolden()).WithHideDeployHint().WithProductOnlyHeader().Format()
			if formatterSharedDocumentBody(out) != formatterSharedDocumentBody(preview) {
				t.Fatalf("plan and deploy preview differ:\n%s\n%s", out, preview)
			}
			for _, want := range []string{
				"1/4 Upload lvx-auth sidecar binaries to project storage",
				"2/4 Build image q1-img (img-e4jnbp8j)", "3/4 Build image q2-img (img-04st8u0s)",
				"4/4 Build image q3-img (img-o2xnp5ik)", "Result: PENDING (4 operations)",
			} {
				if !strings.Contains(out, want) {
					t.Fatalf("missing %q:\n%s", want, out)
				}
			}
			if got := strings.Contains(out, "Order of Operations lists 4 pending steps; Plan Diff Summary shows YAML for 3"); got != tc.verbose {
				t.Fatalf("partial coverage explanation should appear only in verbose output:\n%s", out)
			}
			if strings.Contains(out, "Image build ensures") || strings.Contains(out, "auth_binaries") || strings.Count(out, "\n  Build image\n") != 3 {
				t.Fatalf("unexpected image diffs or obsolete info message:\n%s", out)
			}
			clioutput.AssertDocumentInvariants(t, tc.name, out)
			clioutput.AssertGolden(t, "format_image_builds_auth_"+tc.name, out)
		})
	}
}
