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
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/repository"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type livePreflightProcessFunc func(context.Context, string, ...string) ([]byte, error)

func (f livePreflightProcessFunc) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return f(ctx, name, args...)
}

func TestLoadLiveScenarioPreflightConfigNeverIncludesSecretValuesInErrors(t *testing.T) {
	values := validLivePreflightEnvironment()
	values[EnvE2EAWSRequireDockerHub] = "true"
	values[plantypes.EnvVarDockerHubToken] = "must-not-leak"

	_, err := loadLiveScenarioPreflightConfig("/source", func(name string) string { return values[name] })
	if err == nil {
		t.Fatal("expected exact flag validation failure")
	}
	if strings.Contains(err.Error(), "must-not-leak") || !strings.Contains(err.Error(), "recovery:") {
		t.Fatalf("unsafe or unactionable preflight error: %v", err)
	}
}

func TestLoadLiveScenarioPreflightConfigRequiresDNSControl(t *testing.T) {
	values := validLivePreflightEnvironment()
	values[EnvE2EAWSExpectedDNSZone] = "lvxdeploy.com"

	_, err := loadLiveScenarioPreflightConfig("/source", func(name string) string { return values[name] })
	if err == nil || !strings.Contains(err.Error(), "LVX_E2E_AWS_DNS_CONTROL_CONFIRMED=1") {
		t.Fatalf("expected DNS recovery instruction, got %v", err)
	}
	values[EnvE2EAWSDNSControlConfirmed] = "1"
	config, err := loadLiveScenarioPreflightConfig("/source", func(name string) string { return values[name] })
	if err != nil {
		t.Fatal(err)
	}
	if config.ExpectedDNSZone != "lvxdeploy.com" || !config.DNSControlConfirmed {
		t.Fatalf("unexpected DNS config: %+v", config)
	}
}

func TestLoadLiveScenarioPreflightConfigSelectsT4WithBoundedCapacity(t *testing.T) {
	values := validLivePreflightEnvironment()
	values[EnvE2EAWSPreflightInstanceType] = "g4dn.xlarge"
	values[EnvE2EAWSMaxGPUInstances] = "2"
	config, err := loadLiveScenarioPreflightConfig("/source", func(name string) string { return values[name] })
	if err != nil || config.InstanceType != "g4dn.xlarge" {
		t.Fatalf("expected T4 configuration, got %+v, %v", config, err)
	}
	values[EnvE2EAWSMaxGPUInstances] = "3"
	if _, err := loadLiveScenarioPreflightConfig("/source", func(name string) string { return values[name] }); err == nil {
		t.Fatal("expected T4 instance ceiling rejection")
	}
	values[EnvE2EAWSMaxGPUInstances] = "2"
	values[EnvE2EAWSPreflightInstanceType] = "g6e.4xlarge"
	values[EnvE2EAWSMaxGVTvCPUs] = "32"
	config, err = loadLiveScenarioPreflightConfig("/source", func(name string) string { return values[name] })
	if err != nil || config.InstanceType != "g6e.4xlarge" || config.MaxGVTvCPUs != 32 {
		t.Fatalf("expected single-L40S fallback configuration, got %+v, %v", config, err)
	}
	values[EnvE2EAWSPreflightInstanceType] = "p5.48xlarge"
	if _, err := loadLiveScenarioPreflightConfig("/source", func(name string) string { return values[name] }); err == nil {
		t.Fatal("expected unsupported preflight type rejection")
	}
}

func TestSummarizeLiveGPUPlanAcceptsOnlySelectedT4(t *testing.T) {
	image := livePreflightImage("img-test1234")
	image.InstanceType = "g4dn.xlarge"
	image.Resolved.GPU.InstanceType = "g4dn.xlarge"
	project := plantypes.Project{Images: []plantypes.Image{image}}
	if _, err := summarizeLiveGPUPlan(project, state.Project{}, "g4dn.xlarge"); err != nil {
		t.Fatal(err)
	}
	if _, err := summarizeLiveGPUPlan(project, state.Project{}, livePreflightInstanceType); err == nil {
		t.Fatal("expected mismatched instance type rejection")
	}
}

func TestLiveGVTvCPUCeilingUsesAccountInventoryAndAWSMetadata(t *testing.T) {
	project := liveAWSProject{Profile: "qualification-test", Region: "us-west-2"}
	for _, tc := range []struct {
		name, inventory, metadata string
		planned, limit            int
		wantError                 bool
	}{
		{"empty account fits", `{"Reservations":[]}`, `{"InstanceTypes":[{"InstanceType":"g4dn.xlarge","VCpuInfo":{"DefaultVCpus":4}}]}`, 2, 8, false},
		{"other family consumes headroom", `{"Reservations":[{"Instances":[{"InstanceType":"g6.2xlarge"}]}]}`, `{"InstanceTypes":[{"InstanceType":"g4dn.xlarge","VCpuInfo":{"DefaultVCpus":4}},{"InstanceType":"g6.2xlarge","VCpuInfo":{"DefaultVCpus":8}}]}`, 1, 8, true},
		{"unknown metadata fails closed", `{"Reservations":[{"Instances":[{"InstanceType":"g6.2xlarge"}]}]}`, `{"InstanceTypes":[{"InstanceType":"g4dn.xlarge","VCpuInfo":{"DefaultVCpus":4}}]}`, 1, 16, true},
		{"missing inventory fails closed", `{}`, `{"InstanceTypes":[]}`, 1, 8, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := livePreflightProcessFunc(func(_ context.Context, name string, args ...string) ([]byte, error) {
				if name != "aws" {
					t.Fatalf("unexpected process %s", name)
				}
				if len(args) > 1 && args[1] == "describe-instances" {
					return []byte(tc.inventory), nil
				}
				return []byte(tc.metadata), nil
			})
			err := checkLiveGVTvCPUCeiling(context.Background(), runner, project, "g4dn.xlarge", tc.planned, tc.limit)
			if (err != nil) != tc.wantError {
				t.Fatalf("got error %v, want error %t", err, tc.wantError)
			}
		})
	}
}

func validLivePreflightEnvironment() map[string]string {
	return map[string]string{
		EnvE2EAWSProjectDir:          "/source/.lvx-deploy/live/scenario",
		EnvE2EAWSExpectedProjectID:   "prj-test1234",
		EnvE2EAWSExpectedProjectName: "live-e2e-fixture",
		EnvE2EAWSExpectedAccountID:   "123456789012",
		EnvE2EAWSExpectedRegion:      "us-west-2",
		EnvE2EAWSExpectedProfile:     "qualification-test",
		EnvE2EAWSMaxGPUInstances:     "1",
	}
}

func TestRunLiveScenarioPreflightPassesWithFakeCloudProcesses(t *testing.T) {
	sourceRoot, projectDir := writeLivePreflightFixture(t, 1)
	config := validLiveScenarioConfig(sourceRoot, projectDir, 1)

	var processCalls []string
	runner := livePreflightProcessFunc(func(_ context.Context, name string, args ...string) ([]byte, error) {
		processCalls = append(processCalls, name+" "+strings.Join(args, " "))
		switch name {
		case "git":
			return nil, nil
		case "aws":
			return []byte(`{"InstanceTypeOfferings":[{"InstanceType":"g5.xlarge","LocationType":"region","Location":"us-west-2"}]}`), nil
		default:
			return nil, fmt.Errorf("unexpected process")
		}
	})
	candidateCalls := 0
	checks, err := runLiveScenarioPreflight(context.Background(), config, liveScenarioPreflightDeps{
		Process: runner,
		RunCandidate: func(context.Context) *CmdResult {
			candidateCalls++
			return &CmdResult{ExitCode: 0, Output: strings.Join([]string{
				"Automation Role",
				"Identity",
				"Project Account",
				ec2quota.FamilyGVT.QuotaName(),
				"Result: READY",
			}, "\n")}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if candidateCalls != 1 || len(checks) < 6 {
		t.Fatalf("candidate calls = %d, checks = %+v", candidateCalls, checks)
	}
	joined := strings.Join(processCalls, "\n")
	for _, want := range []string{"git -C", "aws ec2 describe-instance-type-offerings", "--profile qualification-test", "--region us-west-2"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("process calls missing %q:\n%s", want, joined)
		}
	}
}

func TestRunLiveScenarioPreflightUsesSelectedT4Offering(t *testing.T) {
	sourceRoot, projectDir := writeLivePreflightFixture(t, 1)
	repo := repository.NewWithPaths(filepath.Join(projectDir, defaults.PlanFileName), filepath.Join(projectDir, defaults.StateFileName))
	project, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	project.Images[0].InstanceType = "g4dn.xlarge"
	project.Images[0].Resolved.GPU.InstanceType = "g4dn.xlarge"
	if err := repo.WritePlan(project); err != nil {
		t.Fatal(err)
	}
	config := validLiveScenarioConfig(sourceRoot, projectDir, 1)
	config.InstanceType = "g4dn.xlarge"
	runner := livePreflightProcessFunc(func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == "git" {
			return nil, nil
		}
		if name != "aws" || !strings.Contains(strings.Join(args, " "), "Values=g4dn.xlarge") {
			t.Fatalf("unexpected offering call: %s %v", name, args)
		}
		return []byte(`{"InstanceTypeOfferings":[{"InstanceType":"g4dn.xlarge"}]}`), nil
	})
	checks, err := runLiveScenarioPreflight(context.Background(), config, liveScenarioPreflightDeps{
		Process: runner,
		RunCandidate: func(context.Context) *CmdResult {
			return &CmdResult{ExitCode: 0, Output: "Automation Role Identity Project Account " + ec2quota.FamilyGVT.QuotaName() + " Result: READY"}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fmt.Sprint(checks), "g4dn.xlarge") {
		t.Fatalf("T4 offering missing from checks: %+v", checks)
	}
}

func TestRunLiveScenarioPreflightStopsBeforeCloudChecksWhenCredentialMissing(t *testing.T) {
	sourceRoot, projectDir := writeLivePreflightFixture(t, 1)
	config := validLiveScenarioConfig(sourceRoot, projectDir, 1)
	config.DockerHubTokenPresent = false
	processCalls := 0
	candidateCalls := 0

	_, err := runLiveScenarioPreflight(context.Background(), config, liveScenarioPreflightDeps{
		Process: livePreflightProcessFunc(func(context.Context, string, ...string) ([]byte, error) {
			processCalls++
			return nil, nil
		}),
		RunCandidate: func(context.Context) *CmdResult {
			candidateCalls++
			return &CmdResult{ExitCode: 0}
		},
	})
	if err == nil || !strings.Contains(err.Error(), "export DOCKER_HUB_TOKEN") {
		t.Fatalf("expected credential recovery, got %v", err)
	}
	if processCalls != 0 || candidateCalls != 0 {
		t.Fatalf("cloud/candidate checks ran after local prerequisite failure: process=%d candidate=%d", processCalls, candidateCalls)
	}
}

func TestRunLiveScenarioPreflightDoesNotExposeCandidateFailureOutput(t *testing.T) {
	sourceRoot, projectDir := writeLivePreflightFixture(t, 1)
	config := validLiveScenarioConfig(sourceRoot, projectDir, 1)
	runner := successfulLivePreflightProcess()

	_, err := runLiveScenarioPreflight(context.Background(), config, liveScenarioPreflightDeps{
		Process: runner,
		RunCandidate: func(context.Context) *CmdResult {
			return &CmdResult{ExitCode: 1, Err: fmt.Errorf("exit 1"), Output: "Authorization: Bearer must-not-leak"}
		},
	})
	if err == nil {
		t.Fatal("expected candidate preflight failure")
	}
	if strings.Contains(err.Error(), "must-not-leak") || strings.Contains(err.Error(), "Bearer") {
		t.Fatalf("candidate output leaked into preflight error: %v", err)
	}
}

func TestRunLiveScenarioPreflightRequiresQuotaEvidenceForPendingGPUWork(t *testing.T) {
	sourceRoot, projectDir := writeLivePreflightFixture(t, 1)
	config := validLiveScenarioConfig(sourceRoot, projectDir, 1)

	_, err := runLiveScenarioPreflight(context.Background(), config, liveScenarioPreflightDeps{
		Process: successfulLivePreflightProcess(),
		RunCandidate: func(context.Context) *CmdResult {
			return &CmdResult{ExitCode: 0, Output: "Automation Role\nIdentity\nProject Account\nResult: READY"}
		},
	})
	if err == nil || !strings.Contains(err.Error(), "G and VT On-Demand vCPU quota row") {
		t.Fatalf("expected quota evidence recovery, got %v", err)
	}
}

func successfulLivePreflightProcess() liveProcessRunner {
	return livePreflightProcessFunc(func(_ context.Context, name string, _ ...string) ([]byte, error) {
		switch name {
		case "git":
			return nil, nil
		case "aws":
			return []byte(`{"InstanceTypeOfferings":[{"InstanceType":"g5.xlarge"}]}`), nil
		default:
			return nil, fmt.Errorf("unexpected process")
		}
	})
}

func TestSummarizeLiveGPUPlanCountsPendingBuildsAndServiceCapacity(t *testing.T) {
	planProject := plantypes.Project{
		Images: []plantypes.Image{
			livePreflightImage("img-test1234"),
			livePreflightImage("img-test5678"),
		},
		Services: []plantypes.Service{{
			Component:    plantypes.ComponentID("srv-test1234"),
			InstanceType: livePreflightInstanceType,
			GPU:          &plantypes.ImageGPU{InstanceType: livePreflightInstanceType, Count: 1, VCPU: 4},
			Scaling:      plantypes.ServiceScaling{MinInstances: 1, MaxInstances: 2},
		}},
	}
	summary, err := summarizeLiveGPUPlan(planProject, state.Project{}, livePreflightInstanceType)
	if err != nil {
		t.Fatal(err)
	}
	if summary.ImageBuildWorkers != 2 || summary.ServiceInstances != 2 || summary.PendingGPUInstances != 4 || summary.MaximumInstances != 4 {
		t.Fatalf("unexpected GPU summary: %+v", summary)
	}

	planProject.Images[0].InstanceType = "g4dn.xlarge"
	planProject.Images[0].Resolved.GPU.InstanceType = "g4dn.xlarge"
	if _, err := summarizeLiveGPUPlan(planProject, state.Project{}, livePreflightInstanceType); err == nil {
		t.Fatal("expected non-qualified instance type to fail preflight")
	}
}

func TestValidateLiveWorkspaceRejectsDuplicateProjectName(t *testing.T) {
	sourceRoot, projectDir := writeLivePreflightFixture(t, 0)
	duplicateDir := filepath.Join(sourceRoot, defaults.LocalConfigDir, "live", "duplicate")
	if err := os.MkdirAll(duplicateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeLiveAWSProjectFixture(t, duplicateDir, true)

	err := validateLiveWorkspace(sourceRoot, projectDir, "prj-test1234", "live-e2e-fixture")
	if err == nil || !strings.Contains(err.Error(), "remove or rename the duplicate") {
		t.Fatalf("expected duplicate recovery, got %v", err)
	}
}

func TestValidateLiveWorkspaceAllowsMutationLock(t *testing.T) {
	sourceRoot, projectDir := writeLivePreflightFixture(t, 0)
	path := filepath.Join(projectDir, defaults.MutationLockRelPath)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateLiveWorkspace(sourceRoot, projectDir, "prj-test1234", "live-e2e-fixture"); err != nil {
		t.Fatalf("persistent mutation lock should be allowed: %v", err)
	}
}

func TestValidateLiveWorkspaceAllowsProjectGitignore(t *testing.T) {
	sourceRoot, projectDir := writeLivePreflightFixture(t, 0)
	if err := os.WriteFile(filepath.Join(projectDir, ".gitignore"), []byte("lvx-state.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := validateLiveWorkspace(sourceRoot, projectDir, "prj-test1234", "live-e2e-fixture"); err != nil {
		t.Fatalf("expected project .gitignore to be allowed, got %v", err)
	}
}

func writeLivePreflightFixture(t *testing.T, pendingImages int) (string, string) {
	t.Helper()
	sourceRoot := t.TempDir()
	projectDir := filepath.Join(sourceRoot, defaults.LocalConfigDir, "live", "scenario")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeLiveAWSProjectFixture(t, projectDir, true)
	if pendingImages == 0 {
		return sourceRoot, projectDir
	}
	repo := repository.NewWithPaths(
		filepath.Join(projectDir, defaults.PlanFileName),
		filepath.Join(projectDir, defaults.StateFileName),
	)
	planProject, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < pendingImages; i++ {
		imageID := fmt.Sprintf("img-test%04d", 1234+i)
		planProject.Images = append(planProject.Images, livePreflightImage(imageID))
	}
	if err := repo.WritePlan(planProject); err != nil {
		t.Fatal(err)
	}
	return sourceRoot, projectDir
}

func livePreflightImage(imageID string) plantypes.Image {
	return plantypes.Image{
		Component:    plantypes.ComponentID(imageID),
		InstanceType: livePreflightInstanceType,
		Resolved: &plantypes.ImageResolution{
			GPU: &plantypes.ImageGPU{
				InstanceType: livePreflightInstanceType,
				Model:        "A10G",
				Count:        1,
				VCPU:         4,
			},
		},
	}
}

func validLiveScenarioConfig(sourceRoot, projectDir string, maxGPU int) liveScenarioPreflightConfig {
	return liveScenarioPreflightConfig{
		SourceRoot:              sourceRoot,
		ProjectDir:              projectDir,
		ExpectedProjectID:       "prj-test1234",
		ExpectedProjectName:     "live-e2e-fixture",
		ExpectedAccountID:       "123456789012",
		ExpectedRegion:          "us-west-2",
		ExpectedProfile:         "qualification-test",
		MaxGPUInstances:         maxGPU,
		RequireDockerHubToken:   maxGPU > 0,
		DockerHubTokenPresent:   maxGPU > 0,
		RequireHuggingFaceToken: false,
	}
}
