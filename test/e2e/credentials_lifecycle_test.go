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

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/state"
)

func TestCredentialCommands_DeployedLifecycleAndRedaction(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("credential-lifecycle", "us-west-2").AssertSuccess(t)
	repo := repository.NewWithPaths(
		filepath.Join(h.tempDir, defaults.PlanFileName),
		filepath.Join(h.tempDir, defaults.StateFileName),
	)
	const sentinel = "must-not-appear-credential-token"

	addDocker := h.RunWithEnv([]string{"DOCKER_HUB_TOKEN=" + sentinel}, "credentials", "add", "dockerhub", "--username", "first-user").AssertSuccess(t)
	addHF := h.RunWithEnv([]string{"HUGGING_FACE_TOKEN=" + sentinel}, "credentials", "add", "huggingface").AssertSuccess(t)
	if strings.Contains(addDocker.Output+addHF.Output+h.ReadPlanFile(), sentinel) {
		t.Fatal("credential token leaked into command output or plan")
	}

	planProj, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if !planProj.Credentials.HuggingFace.Enabled || planProj.Credentials.HuggingFace.OnDeploy != common.ActionCreate {
		t.Fatalf("hugging_face = %+v, want enabled CREATE", planProj.Credentials.HuggingFace)
	}
	planProj.Credentials.DockerHub.OnDeploy = ""
	planProj.Credentials.HuggingFace.OnDeploy = ""
	if err := repo.WritePlan(planProj); err != nil {
		t.Fatal(err)
	}

	stateProj := state.Project{
		ID:   planProj.ID,
		Name: planProj.Name,
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Region: "us-west-2",
		}},
	}
	stateProj.Provider.AWS.Secrets.DockerHub.CredentialsSecretARN = "arn:docker"
	stateProj.Provider.AWS.Secrets.HuggingFace.CredentialsSecretARN = "arn:hf"
	if err := repo.WriteState(stateProj); err != nil {
		t.Fatal(err)
	}

	h.Run("credentials", "delete", "dockerhub", "--yes").AssertSuccess(t)
	h.Run("credentials", "delete", "huggingface", "--yes").AssertSuccess(t)
	planProj, _ = repo.ReadPlan()
	if planProj.Credentials.DockerHub.OnDeploy != common.ActionDelete || planProj.Credentials.HuggingFace.OnDeploy != common.ActionDelete {
		t.Fatalf("delete intent missing: %+v", planProj.Credentials)
	}

	h.Run("credentials", "restore", "dockerhub").AssertSuccess(t)
	h.Run("credentials", "restore", "huggingface").AssertSuccess(t)
	planProj, _ = repo.ReadPlan()
	if planProj.Credentials.DockerHub.OnDeploy != "" || planProj.Credentials.HuggingFace.OnDeploy != "" || !planProj.Credentials.HuggingFace.Enabled {
		t.Fatalf("restore did not retain durable credentials: %+v", planProj.Credentials)
	}

	refreshDocker := h.RunWithEnv([]string{"DOCKER_HUB_TOKEN=" + sentinel}, "credentials", "refresh", "docker_hub").AssertSuccess(t)
	refreshHF := h.RunWithEnv([]string{"HUGGING_FACE_TOKEN=" + sentinel}, "credentials", "refresh", "huggingface").AssertSuccess(t)
	planProj, _ = repo.ReadPlan()
	if planProj.Credentials.DockerHub.OnDeploy != common.ActionUpdate || planProj.Credentials.HuggingFace.OnDeploy != common.ActionUpdate {
		t.Fatalf("refresh intent missing: %+v", planProj.Credentials)
	}
	stateBody, err := os.ReadFile(filepath.Join(h.tempDir, defaults.StateFileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(refreshDocker.Output+refreshHF.Output+h.ReadPlanFile()+string(stateBody), sentinel) {
		t.Fatal("credential token leaked into output, plan, or state")
	}

	planProj.Credentials.DockerHub.OnDeploy = ""
	if err := repo.WritePlan(planProj); err != nil {
		t.Fatal(err)
	}
	h.Run("credentials", "edit", "dockerhub", "--username", "second-user").
		AssertSuccess(t).AssertContains(t, "Docker Hub username edited in lvx-plan.yaml").AssertNotContains(t, "%!(EXTRA")
	planProj, _ = repo.ReadPlan()
	if planProj.Credentials.DockerHub.Username != "second-user" || planProj.Credentials.DockerHub.OnDeploy != common.ActionUpdate {
		t.Fatalf("docker_hub edit = %+v, want second-user UPDATE", planProj.Credentials.DockerHub)
	}
}

func TestCredentialCommands_StateOnlyHuggingFaceCanBeDeleted(t *testing.T) {
	h := NewTestHelper(t)
	h.InitProject("credential-delete", "us-west-2").AssertSuccess(t)
	repo := repository.NewWithPaths(
		filepath.Join(h.tempDir, defaults.PlanFileName),
		filepath.Join(h.tempDir, defaults.StateFileName),
	)
	planProj, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	stateProj := state.Project{
		ID:   planProj.ID,
		Name: planProj.Name,
		Provider: state.ProjectProvider{AWS: &state.ProviderAWS{
			Region: "us-west-2",
		}},
	}
	stateProj.Provider.AWS.Secrets.HuggingFace.CredentialsSecretARN = "arn:hf-incomplete"
	if err := repo.WriteState(stateProj); err != nil {
		t.Fatal(err)
	}

	h.Run("credentials", "delete", "huggingface", "--yes").AssertSuccess(t)
	planProj, err = repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	if !planProj.Credentials.HuggingFace.Enabled || planProj.Credentials.HuggingFace.OnDeploy != common.ActionDelete {
		t.Fatalf("incomplete state credential was not planned for deletion: %+v", planProj.Credentials.HuggingFace)
	}
}
