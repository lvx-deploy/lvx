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
	"lvx-deploy/internal/clioutput/styles"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func TestStepCheckboxGlyphs(t *testing.T) {
	f := &Formatter{
		sty: styles.New(false),
		diff: &planner.DiffResult{
			Plan:  &types.Project{ID: "prj-test"},
			State: &types.Project{ID: "prj-test"},
		},
	}
	op := planner.Operation{ComponentType: common.ComponentKindService, ComponentID: "srv-test"}

	if got := f.stepCheckbox(op, nil, "any"); got != "•" {
		t.Fatalf("nil journal: %q", got)
	}

	j := &state.AWSDeployJournal{Steps: map[string]state.Step{
		"ok":   {Status: state.StatusSuccess},
		"fail": {Status: state.StatusFailed},
		"skip": {Status: state.StatusSkipped},
	}}
	if got := f.stepCheckbox(op, j, "ok"); got != "[✓]" {
		t.Fatalf("success: %q", got)
	}
	if got := f.stepCheckbox(op, j, "fail"); got != "[✗]" {
		t.Fatalf("fail: %q", got)
	}
	if got := f.stepCheckbox(op, j, "skip"); got != "[✓]" {
		t.Fatalf("skipped: %q", got)
	}
	if got := f.stepCheckbox(op, j, "missing"); got != "•" {
		t.Fatalf("missing: %q", got)
	}
}

func TestFormatCredentialWarningsSection(t *testing.T) {
	t.Setenv("DOCKER_HUB_TOKEN", "")
	plan := &types.Project{
		ID:   "prj-test",
		Name: "demo",
	}
	plan.Credentials.DockerHub.Username = "user"
	plan.Credentials.DockerHub.OnDeploy = common.ActionCreate

	f := &Formatter{
		diff: &planner.DiffResult{
			Plan:  plan,
			State: &types.Project{ID: "prj-test"},
			Credentials: planner.CredentialsDiff{
				DockerHubSecret: common.ActionCreate,
			},
		},
		sty: styles.New(false),
	}

	got := f.Format()
	if !strings.Contains(got, "DOCKER_HUB_TOKEN") {
		t.Fatalf("expected Docker Hub warning:\n%s", got)
	}
	if !strings.Contains(got, "<!>") {
		t.Fatalf("expected StatusLine warn glyph:\n%s", got)
	}
	if strings.Contains(got, "Warning:") {
		t.Fatalf("unexpected redundant Warning: prefix:\n%s", got)
	}
	if !strings.Contains(got, "Older images may expire soon after the policy first applies") {
		t.Fatalf("expected retention notice before deploy:\n%s", got)
	}
}

func TestFormatCredentialWarningsSkippedWhenNotPlanned(t *testing.T) {
	t.Setenv("DOCKER_HUB_TOKEN", "")
	plan := &types.Project{
		ID:   "prj-test",
		Name: "demo",
	}
	plan.Credentials.DockerHub.Username = "user"

	f := &Formatter{
		diff: &planner.DiffResult{
			Plan:  plan,
			State: &types.Project{ID: "prj-test"},
		},
		sty: styles.New(false),
	}

	got := f.Format()
	if strings.Contains(got, "DOCKER_HUB_TOKEN") {
		t.Fatalf("expected no Docker Hub warning when credentials are not planned:\n%s", got)
	}
}

func TestFormatEmptyGolden(t *testing.T) {
	plan := &types.Project{ID: "prj-test", Name: "demo"}
	statePrj := &types.Project{ID: "prj-test", Name: "demo"}
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan:  plan,
			State: statePrj,
		},
		sty: styles.New(false),
	}
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, "format_empty", got)
	clioutput.AssertGolden(t, "format_empty", got)
}

func TestFormatPendingOpsDeployHintGolden(t *testing.T) {
	plan := &types.Project{ID: "prj-test", Name: "demo"}
	statePrj := &types.Project{ID: "prj-test", Name: "demo"}
	key := types.Key{ID: "key-test", Plan: types.KeyConfig{Name: "api"}}
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan:  plan,
			State: statePrj,
			Keys:  planner.KeyDiff{ToCreate: []types.Key{key}},
		},
		operations: []planner.Operation{{
			Number:        1,
			Total:         1,
			Action:        common.ActionCreate,
			ComponentType: common.ComponentKindKey,
			ComponentID:   "key-test",
			ComponentName: "api",
		}},
		sty: styles.New(false),
	}
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, "format_pending_deploy_hint", got)
	clioutput.AssertGolden(t, "format_pending_deploy_hint", got)
}

func TestHasPendingOperationsImagesOnly(t *testing.T) {
	plan := &types.Project{ID: "prj-test", Name: "demo"}
	f := &Formatter{
		diff: &planner.DiffResult{
			Plan:  plan,
			State: &types.Project{ID: "prj-test"},
			Images: planner.ImageDiff{
				ToBuild: []plantypes.Image{{Component: plantypes.ComponentIDName("img-1", "bundle")}},
			},
		},
		sty: styles.New(false),
	}
	if !f.hasPendingOperations() {
		t.Fatal("expected hasPendingOperations for image-only diff")
	}
	got := f.Format()
	if !strings.Contains(got, "Run `lvx deploy` to apply these changes") {
		t.Fatalf("expected deploy hint for image-only plan:\n%s", got)
	}
}

func TestRunningWorkerNoticeNoEmoji(t *testing.T) {
	f := &Formatter{sty: styles.New(false)}
	worker := &common.StagingWorkerSnapshot{InstanceID: "i-abc"}
	got := f.runningWorkerNotice(worker, "Model")
	if strings.Contains(got, "\u2139") || strings.Contains(got, "ℹ️") {
		t.Fatalf("unexpected emoji: %q", got)
	}
	if !strings.Contains(got, "Model staging worker (i-abc) is running") {
		t.Fatalf("unexpected notice: %q", got)
	}
}

func TestFormatMultiComponentOrderOfOpsDefaultGolden(t *testing.T) {
	f := multiComponentFormatter(false)
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, "format_order_of_ops_default", got)
	clioutput.AssertGolden(t, "format_order_of_ops_default", got)
}

func TestFormatMultiComponentOrderOfOpsVerboseGolden(t *testing.T) {
	f := multiComponentFormatter(true)
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, "format_order_of_ops_verbose", got)
	clioutput.AssertGolden(t, "format_order_of_ops_verbose", got)
}

func TestFormatPlanDiffDocumentGolden(t *testing.T) {
	f := planDiffDocumentFormatter()
	got := f.Format()
	clioutput.AssertDocumentInvariants(t, "format_plan_diff_document", got)
	clioutput.AssertGolden(t, "format_plan_diff_document", got)
}

func TestFormatOmitHeaderSeparatesHeaderFromBody(t *testing.T) {
	f := NewFormatterFromExecutionPlan(&planner.ExecutionPlan{
		Diff: &planner.DiffResult{
			Plan:  &types.Project{ID: "prj-test", Name: "demo"},
			State: &types.Project{ID: "prj-test"},
		},
	}, "lvx-plan.yaml", "lvx-state.yaml", false)
	f.sty = styles.New(false)

	full := f.Format()
	header := f.Header()
	body := f.WithOmitHeader().Format()
	if strings.HasPrefix(body, "LVX Deploy") {
		t.Fatalf("body repeats header: %q", body)
	}
	if got, want := full, header+"\n\n"+body; got != want {
		t.Fatalf("full plan =\n%q\nwant\n%q", got, want)
	}
	clioutput.AssertDocumentInvariants(t, "omit header body", body)
}

func TestFormat_CredentialTokenRefreshVisible(t *testing.T) {
	planProj := &types.Project{
		ID:   "prj-test",
		Name: "demo",
		Provider: plantypes.Provider{
			AWS: &plantypes.ProviderAWS{Region: "us-west-1"},
		},
		Credentials: plantypes.Credentials{
			DockerHub: plantypes.DockerHubCredentials{
				Username: "lucas8811",
				OnDeploy: common.ActionUpdate,
			},
			HuggingFace: plantypes.HuggingFaceCredentials{Enabled: true, OnDeploy: common.ActionUpdate},
		},
	}
	stateProj := &types.Project{
		ID: "prj-test",
		StateProvider: state.ProjectProvider{
			AWS: &state.ProviderAWS{
				Secrets: state.ProviderSecrets{
					DockerHub:   state.DockerHubSecret{CredentialsSecretARN: "arn:docker"},
					HuggingFace: state.HuggingFaceSecret{CredentialsSecretARN: "arn:hf"},
				},
			},
		},
	}
	f := NewFormatter(planProj, stateProj, "lvx-plan.yaml", "lvx-state.yaml", false)
	f.WithEntryDiffs(true).WithStyles(styles.New(false)).WithOmitHeader().WithHideDeployHint()
	got := f.Format()
	for _, want := range []string{
		"Update Docker Hub credential",
		"on_deploy: UPDATE",
		"username: lucas8811",
		"Update Hugging Face credential",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("plan output missing %q:\n%s", want, got)
		}
	}
}
