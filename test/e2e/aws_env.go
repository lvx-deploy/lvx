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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/repository"
	plantypes "lvx-deploy/internal/types/plan"

	"gopkg.in/yaml.v3"
)

// Environment variables for opt-in live AWS e2e. Default go test skips these.
const (
	EnvE2EAWS                      = "LVX_E2E_AWS"
	EnvE2EAWSProjectDir            = "LVX_E2E_AWS_PROJECT_DIR"
	EnvE2EAWSExpectedProjectID     = "LVX_E2E_AWS_EXPECT_PROJECT_ID"
	EnvE2EAWSExpectedProjectName   = "LVX_E2E_AWS_EXPECT_PROJECT_NAME"
	EnvE2EAWSExpectedAccountID     = "LVX_E2E_AWS_EXPECT_ACCOUNT_ID"
	EnvE2EAWSExpectedRegion        = "LVX_E2E_AWS_EXPECT_REGION"
	EnvE2EAWSExpectedProfile       = "LVX_E2E_AWS_EXPECT_PROFILE"
	EnvE2EAWSMaxGPUInstances       = "LVX_E2E_AWS_MAX_GPU_INSTANCES"
	EnvE2EAWSPreflightInstanceType = "LVX_E2E_AWS_PREFLIGHT_INSTANCE_TYPE"
	EnvE2EAWSMaxGVTvCPUs           = "LVX_E2E_AWS_MAX_GVT_VCPUS"
	EnvE2EAWSRequireDockerHub      = "LVX_E2E_AWS_REQUIRE_DOCKER_HUB_TOKEN"
	EnvE2EAWSRequireHuggingFace    = "LVX_E2E_AWS_REQUIRE_HUGGING_FACE_TOKEN"
	EnvE2EAWSExpectedDNSZone       = "LVX_E2E_AWS_EXPECT_DNS_ZONE"
	EnvE2EAWSDNSControlConfirmed   = "LVX_E2E_AWS_DNS_CONTROL_CONFIRMED"
	EnvE2EAWSServiceID             = "LVX_E2E_AWS_SERVICE_ID"
	EnvE2EAWSRunPreflight          = "LVX_E2E_AWS_RUN_PREFLIGHT"
	EnvE2EAWSRunScaling            = "LVX_E2E_AWS_RUN_SCALING"
	EnvE2EAWSRunDeployPlan         = "LVX_E2E_AWS_RUN_DEPLOY_PLAN"
	EnvE2EAWSRunConcurrentImages   = "LVX_E2E_AWS_RUN_CONCURRENT_IMAGES"
	EnvE2EAWSRunConcurrentServices = "LVX_E2E_AWS_RUN_CONCURRENT_SERVICES"
	EnvE2EAWSRunModelDiversity     = "LVX_E2E_AWS_RUN_MODEL_DIVERSITY"
	EnvE2EAWSEndpointID            = "LVX_E2E_AWS_ENDPOINT_ID"
	EnvE2EAWSRunEndpointRetarget   = "LVX_E2E_AWS_RUN_ENDPOINT_RETARGET"
)

func skipUnlessLiveAWS(t *testing.T) {
	t.Helper()
	if !liveAWSOptedIn(os.Getenv) {
		t.Skip("set " + EnvE2EAWS + "=1 to run live AWS e2e")
	}
}

func liveAWSOptedIn(getenv func(string) string) bool {
	return strings.TrimSpace(getenv(EnvE2EAWS)) == "1"
}

func requireLiveAWSScenario(t *testing.T, envName string) {
	t.Helper()
	if !liveAWSScenarioOptedIn(os.Getenv, envName) {
		t.Skip("set " + envName + "=1 to run this live AWS scenario")
	}
}

func liveAWSScenarioOptedIn(getenv func(string) string, envName string) bool {
	return strings.TrimSpace(getenv(envName)) == "1"
}

type liveAWSProject struct {
	Dir       string
	ProjectID string
	Name      string
	Region    string
	AccountID string
	Profile   string
}

func requireAWSProject(t *testing.T) liveAWSProject {
	t.Helper()
	dir := strings.TrimSpace(os.Getenv(EnvE2EAWSProjectDir))
	if dir == "" {
		t.Skip("set " + EnvE2EAWSProjectDir + " to a bootstrapped project directory")
	}
	expectedProjectID := strings.TrimSpace(os.Getenv(EnvE2EAWSExpectedProjectID))
	if expectedProjectID == "" {
		t.Skip("set " + EnvE2EAWSExpectedProjectID + " to acknowledge the exact disposable project")
	}
	project, err := loadLiveAWSProject(dir, expectedProjectID)
	if err != nil {
		t.Fatalf("live AWS project: %v", err)
	}
	return project
}

func loadLiveAWSProject(dir, expectedProjectID string) (liveAWSProject, error) {
	dir = strings.TrimSpace(dir)
	expectedProjectID = strings.TrimSpace(expectedProjectID)
	if dir == "" {
		return liveAWSProject{}, fmt.Errorf("project directory is required")
	}
	if expectedProjectID == "" {
		return liveAWSProject{}, fmt.Errorf("expected disposable project ID is required")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return liveAWSProject{}, fmt.Errorf("resolve project directory: %w", err)
	}
	repo := repository.NewWithPaths(
		filepath.Join(abs, defaults.PlanFileName),
		filepath.Join(abs, defaults.StateFileName),
	)
	planProject, err := repo.ReadPlan()
	if err != nil {
		return liveAWSProject{}, fmt.Errorf("read plan: %w", err)
	}
	stateProject, err := repo.ReadState()
	if err != nil {
		return liveAWSProject{}, fmt.Errorf("read state: %w", err)
	}
	if planProject.ID != stateProject.ID {
		return liveAWSProject{}, fmt.Errorf("plan project %q does not match state project %q", planProject.ID, stateProject.ID)
	}
	if planProject.ID != expectedProjectID {
		return liveAWSProject{}, fmt.Errorf("project %q does not match acknowledged disposable project %q", planProject.ID, expectedProjectID)
	}
	binding := cloudbootstrap.BootstrapBindingFromState(stateProject)
	if !cloudbootstrap.BootstrapIsComplete(binding) {
		return liveAWSProject{}, fmt.Errorf("project %q is not completely bootstrapped", planProject.ID)
	}
	region := ""
	if stateProject.Provider.AWS != nil {
		region = strings.TrimSpace(stateProject.Provider.AWS.Region)
	}
	if planProject.Provider.AWS == nil || strings.TrimSpace(planProject.Provider.AWS.Region) == "" {
		return liveAWSProject{}, fmt.Errorf("project %q has no AWS region in plan", planProject.ID)
	}
	if region != strings.TrimSpace(planProject.Provider.AWS.Region) {
		return liveAWSProject{}, fmt.Errorf("plan region %q does not match bootstrapped state region %q", planProject.Provider.AWS.Region, region)
	}
	profile, err := resolveLiveAWSProfile(abs, planProject, os.Getenv)
	if err != nil {
		return liveAWSProject{}, err
	}
	return liveAWSProject{
		Dir:       abs,
		ProjectID: planProject.ID,
		Name:      planProject.Name,
		Region:    region,
		AccountID: binding.AccountID,
		Profile:   profile,
	}, nil
}

func resolveLiveAWSProfile(dir string, project plantypes.Project, getenv func(string) string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, defaults.LocalConfigRelPath))
	if err == nil {
		var local struct {
			Profile string `yaml:"profile"`
		}
		if err := yaml.Unmarshal(data, &local); err != nil {
			return "", fmt.Errorf("read disposable project AWS profile override: invalid YAML")
		}
		if profile := strings.TrimSpace(local.Profile); profile != "" {
			return profile, nil
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("read disposable project AWS profile override")
	}
	if project.Provider.AWS != nil {
		if profile := strings.TrimSpace(project.Provider.AWS.Profile); profile != "" {
			return profile, nil
		}
	}
	return strings.TrimSpace(getenv("AWS_PROFILE")), nil
}

// NewAWSTestHelper runs the CLI in LVX_E2E_AWS_PROJECT_DIR (not a temp dir).
func NewAWSTestHelper(t *testing.T) *TestHelper {
	t.Helper()
	skipUnlessLiveAWS(t)
	project := requireAWSProject(t)
	binPath, err := ensureE2EBinary()
	if err != nil {
		t.Fatalf("Failed to build binary: %v", err)
	}
	return &TestHelper{
		t:       t,
		tempDir: project.Dir,
		binPath: binPath,
	}
}
