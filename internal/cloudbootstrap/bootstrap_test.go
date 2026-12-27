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

package cloudbootstrap

import (
	"strings"
	"testing"

	"lvx-deploy/internal/cloudbootstrap/template"
	"lvx-deploy/internal/types/state"
)

func TestBootstrapStackName(t *testing.T) {
	t.Parallel()
	got := BootstrapStackName("prj-test1234")
	want := "lvx-prj-test1234-bootstrap"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestParseStackOutputs(t *testing.T) {
	t.Parallel()

	outputs := map[string]string{
		outputAutomationRoleARN:         "arn:aws:iam::111:role/LvxDeployAutomationRole-prj-test1234",
		outputSessionRoleARN:            "arn:aws:iam::111:role/LvxDeploySessionRole-prj-test1234",
		outputSessionInstanceProfileARN: "arn:aws:iam::111:instance-profile/LvxDeploySessionProfile-prj-test1234",
	}
	got, err := ParseStackOutputs("lvx-prj-test1234-bootstrap", "stack-id", outputs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.AutomationRoleARN == "" || got.SessionRoleARN == "" || got.SessionInstanceProfileARN == "" {
		t.Fatalf("missing outputs: %#v", got)
	}
}

func TestApplyBootstrapMetadata_Idempotent(t *testing.T) {
	t.Parallel()

	outputs := StackOutputs{
		StackName:                 "lvx-prj-test1234-bootstrap",
		AutomationRoleARN:         "arn:aws:iam::111:role/LvxDeployAutomationRole-prj-test1234",
		SessionRoleARN:            "arn:aws:iam::111:role/LvxDeploySessionRole-prj-test1234",
		SessionInstanceProfileARN: "arn:aws:iam::111:instance-profile/LvxDeploySessionProfile-prj-test1234",
	}
	stateProj := state.Project{
		ID: "prj-test1234",
		Provider: state.ProjectProvider{
			AWS: &state.ProviderAWS{AccountID: "111", Region: "us-west-2"},
		},
	}

	operatorRoleARN := "arn:aws:iam::111:role/LvxOperators"
	updated, changed := ApplyBootstrapMetadata(stateProj, outputs, []string{operatorRoleARN})
	if !changed {
		t.Fatal("expected first apply to change state")
	}
	if !OperatorRoleARNsEqual(updated.Provider.AWS.OperatorRoleARNs, []string{operatorRoleARN}) {
		t.Fatalf("operator roles = %v", updated.Provider.AWS.OperatorRoleARNs)
	}
	_, changedAgain := ApplyBootstrapMetadata(updated, outputs, []string{operatorRoleARN})
	if changedAgain {
		t.Fatal("expected repeated apply to be unchanged")
	}
}

func TestAutomationSessionRolesDistinct_RuntimeSeparation(t *testing.T) {
	t.Parallel()

	deploy := "arn:aws:iam::111:role/LvxDeployAutomationRole-prj-test1234"
	runtime := "arn:aws:iam::111:role/LvxDeploySessionRole-prj-test1234"
	if !AutomationSessionRolesDistinct(deploy, runtime) {
		t.Fatal("expected deploy and runtime roles to be distinct")
	}
	if AutomationSessionRolesDistinct(deploy, deploy) {
		t.Fatal("expected identical ARNs to fail separation check")
	}
}

func TestProjectBucketARN(t *testing.T) {
	t.Parallel()

	got := ProjectBucketARN("111122223333", "US-WEST-2", "prj-test1234")
	want := "arn:aws:s3:::lvx-deploy-111122223333-us-west-2-prj-test1234"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestBootstrapTemplate_TagGuardrails(t *testing.T) {
	t.Parallel()

	body := template.IAMStackYAML
	for _, needle := range []string{
		"aws:RequestTag/lvx-deploy:managed",
		"aws:ResourceTag/lvx-deploy:project_id",
		"DenyAutomationRoleSelfEscalation",
		"LvxDeployAutomationRole",
		"LvxDeploySessionRole",
		"PermissionsBoundary",
		"DenyPrivilegeEscalation",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("template missing %q", needle)
		}
	}
}

func TestBootstrapTemplate_ProjectScopedResources(t *testing.T) {
	t.Parallel()

	body := template.IAMStackYAML
	projectID := "prj-test1234"
	if !strings.Contains(body, "LvxDeployAutomationRole-${ProjectID}") {
		t.Fatal("expected project-scoped deploy role name")
	}
	if !strings.Contains(body, "lvx-${ProjectID}-*") {
		t.Fatal("expected project-scoped worker role pattern")
	}
	_ = projectID
}
