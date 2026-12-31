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
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"lvx-deploy/internal/awsregion"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/servicescaling"
	"lvx-deploy/internal/types/common"
	plantypes "lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
	"lvx-deploy/internal/validation"
)

const livePreflightInstanceType = "g5.xlarge"

var (
	liveAWSAccountIDPattern = regexp.MustCompile(`^[0-9]{12}$`)
	liveAWSProfilePattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
)

type liveScenarioPreflightConfig struct {
	// Only the campaign runner supplies the exact pending image IDs and types.
	BuildTypes              map[string]string
	ServingID               string // Only an already verified single-instance service may coexist with a build.
	RequireStagingQuota     bool
	SourceRoot              string
	ProjectDir              string
	ExpectedProjectID       string
	ExpectedProjectName     string
	ExpectedAccountID       string
	ExpectedRegion          string
	ExpectedProfile         string
	MaxGPUInstances         int
	MaxGVTvCPUs             int
	InstanceType            string
	RequireDockerHubToken   bool
	DockerHubTokenPresent   bool
	RequireHuggingFaceToken bool
	HuggingFaceTokenPresent bool
	ExpectedDNSZone         string
	DNSControlConfirmed     bool
}

type livePreflightFailure struct {
	Check    string
	Recovery string
}

func (f *livePreflightFailure) Error() string {
	return fmt.Sprintf("live AWS preflight %q failed; recovery: %s", f.Check, f.Recovery)
}

func failLivePreflight(check, recovery string) error {
	return &livePreflightFailure{Check: check, Recovery: recovery}
}

type livePreflightCheck struct {
	Name   string
	Detail string
}

type liveScenarioPreflightDeps struct {
	// Only a revalidated, unlaunched campaign batch can retry existing CREATEs.
	CapacityRetryBaseline func(plantypes.Project, state.Project) (state.Project, error)
	Process               liveProcessRunner
	RunCandidate          func(context.Context) *CmdResult
}

type liveGPUPlanSummary struct {
	ImageBuildWorkers   int
	ServiceInstances    int
	PendingGPUInstances int
	MaximumInstances    int
}

func loadLiveScenarioPreflightConfig(sourceRoot string, getenv func(string) string) (liveScenarioPreflightConfig, error) {
	config := liveScenarioPreflightConfig{
		SourceRoot:          strings.TrimSpace(sourceRoot),
		ProjectDir:          strings.TrimSpace(getenv(EnvE2EAWSProjectDir)),
		ExpectedProjectID:   strings.TrimSpace(getenv(EnvE2EAWSExpectedProjectID)),
		ExpectedProjectName: strings.TrimSpace(getenv(EnvE2EAWSExpectedProjectName)),
		ExpectedAccountID:   strings.TrimSpace(getenv(EnvE2EAWSExpectedAccountID)),
		ExpectedRegion:      strings.TrimSpace(getenv(EnvE2EAWSExpectedRegion)),
		ExpectedProfile:     strings.TrimSpace(getenv(EnvE2EAWSExpectedProfile)),
		ExpectedDNSZone:     strings.TrimSpace(getenv(EnvE2EAWSExpectedDNSZone)),
	}
	if config.SourceRoot == "" {
		return config, failLivePreflight("source checkout", "run the command from the LVX source checkout")
	}
	if config.ProjectDir == "" || config.ExpectedProjectID == "" {
		return config, failLivePreflight("disposable project", "set LVX_E2E_AWS_PROJECT_DIR and LVX_E2E_AWS_EXPECT_PROJECT_ID to the approved disposable project")
	}
	if config.ExpectedProjectName == "" {
		return config, failLivePreflight("unique project name", "set LVX_E2E_AWS_EXPECT_PROJECT_NAME to the exact approved disposable project name")
	}
	if !liveAWSAccountIDPattern.MatchString(config.ExpectedAccountID) {
		return config, failLivePreflight("expected AWS account", "set LVX_E2E_AWS_EXPECT_ACCOUNT_ID to the approved 12-digit account ID; do not copy it into the public record")
	}
	if err := awsregion.Validate(config.ExpectedRegion); err != nil {
		return config, failLivePreflight("expected AWS region", "set LVX_E2E_AWS_EXPECT_REGION to the approved AWS region, such as us-west-2")
	}
	if !liveAWSProfilePattern.MatchString(config.ExpectedProfile) {
		return config, failLivePreflight("expected AWS profile", "set LVX_E2E_AWS_EXPECT_PROFILE to the approved local AWS profile name")
	}
	maxGPU, err := strconv.Atoi(strings.TrimSpace(getenv(EnvE2EAWSMaxGPUInstances)))
	if err != nil || maxGPU < 0 {
		return config, failLivePreflight("GPU ceiling", "set LVX_E2E_AWS_MAX_GPU_INSTANCES to the approved non-negative integer ceiling for this row")
	}
	config.MaxGPUInstances = maxGPU
	if raw := strings.TrimSpace(getenv(EnvE2EAWSMaxGVTvCPUs)); raw != "" {
		config.MaxGVTvCPUs, err = strconv.Atoi(raw)
		if err != nil || config.MaxGVTvCPUs <= 0 {
			return config, failLivePreflight("G/VT vCPU ceiling", "set LVX_E2E_AWS_MAX_GVT_VCPUS to the approved positive regional ceiling")
		}
	}
	config.InstanceType = strings.TrimSpace(getenv(EnvE2EAWSPreflightInstanceType))
	if config.InstanceType == "" {
		config.InstanceType = livePreflightInstanceType
	}
	approvedTypes := map[string]bool{"g4dn.xlarge": true, "g5.xlarge": true, "g5.2xlarge": true, "g6.xlarge": true, "g6.2xlarge": true, "g6e.2xlarge": true, "g6e.4xlarge": true}
	if !approvedTypes[config.InstanceType] {
		return config, failLivePreflight("instance type", "select one of the instance types in the approved workload matrix")
	}
	if config.InstanceType != livePreflightInstanceType && config.MaxGPUInstances > 2 {
		return config, failLivePreflight("GPU ceiling", "workload matrix qualification allows at most two GPU instances")
	}

	config.RequireDockerHubToken, err = exactOptionalLiveFlag(getenv, EnvE2EAWSRequireDockerHub)
	if err != nil {
		return config, err
	}
	config.RequireHuggingFaceToken, err = exactOptionalLiveFlag(getenv, EnvE2EAWSRequireHuggingFace)
	if err != nil {
		return config, err
	}
	config.DNSControlConfirmed, err = exactOptionalLiveFlag(getenv, EnvE2EAWSDNSControlConfirmed)
	if err != nil {
		return config, err
	}
	config.DockerHubTokenPresent = strings.TrimSpace(getenv(plantypes.EnvVarDockerHubToken)) != ""
	config.HuggingFaceTokenPresent = strings.TrimSpace(getenv(plantypes.EnvVarHuggingFaceToken)) != ""

	if config.ExpectedDNSZone != "" {
		if err := validation.Hostname("preflight." + config.ExpectedDNSZone); err != nil {
			return config, failLivePreflight("DNS zone", "set LVX_E2E_AWS_EXPECT_DNS_ZONE to the approved zone name without protocol, path, port, or trailing dot")
		}
		if !config.DNSControlConfirmed {
			return config, failLivePreflight("DNS control", "confirm provider access for the approved zone, then set LVX_E2E_AWS_DNS_CONTROL_CONFIRMED=1")
		}
	} else if config.DNSControlConfirmed {
		return config, failLivePreflight("DNS zone", "set LVX_E2E_AWS_EXPECT_DNS_ZONE when DNS control confirmation is enabled")
	}
	return config, nil
}

func exactOptionalLiveFlag(getenv func(string) string, name string) (bool, error) {
	value := strings.TrimSpace(getenv(name))
	if value == "" {
		return false, nil
	}
	if value != "1" {
		return false, failLivePreflight(name, "set "+name+"=1 when the prerequisite applies, or leave it unset when it does not")
	}
	return true, nil
}

func runLiveScenarioPreflight(ctx context.Context, config liveScenarioPreflightConfig, deps liveScenarioPreflightDeps) ([]livePreflightCheck, error) {
	if deps.Process == nil || deps.RunCandidate == nil {
		return nil, failLivePreflight("preflight implementation", "provide the live process runner and frozen candidate preflight command")
	}
	project, err := loadLiveAWSProject(config.ProjectDir, config.ExpectedProjectID)
	if err != nil {
		return nil, failLivePreflight("disposable project", "repair or recreate the approved bootstrapped disposable project, then re-run preflight")
	}
	if project.Name != config.ExpectedProjectName {
		return nil, failLivePreflight("unique project name", "set LVX_E2E_AWS_EXPECT_PROJECT_NAME to the exact plan name or recreate the disposable project with the approved unique name")
	}
	if project.AccountID != config.ExpectedAccountID {
		return nil, failLivePreflight("AWS account", "switch to the approved AWS profile/account and recreate or select the correctly bootstrapped disposable project")
	}
	if project.Region != config.ExpectedRegion {
		return nil, failLivePreflight("AWS region", "use the approved region in lvx-plan.yaml and LVX_E2E_AWS_EXPECT_REGION; do not substitute regions inside a qualification row")
	}
	if project.Profile != config.ExpectedProfile {
		return nil, failLivePreflight("AWS profile", "update the disposable project's .lvx-deploy/local.yaml or expected profile so both name the approved SSO profile")
	}
	if err := validateLiveWorkspace(config.SourceRoot, project.Dir, project.ProjectID, project.Name); err != nil {
		return nil, err
	}

	if config.RequireDockerHubToken && !config.DockerHubTokenPresent {
		return nil, failLivePreflight("Docker Hub credential", "export DOCKER_HUB_TOKEN in the shell running preflight, then retry; never place the value in the record")
	}
	if config.RequireHuggingFaceToken && !config.HuggingFaceTokenPresent {
		return nil, failLivePreflight("Hugging Face credential", "export HUGGING_FACE_TOKEN in the shell running preflight, then retry; never place the value in the record")
	}

	repo := repository.NewWithPaths(
		filepath.Join(project.Dir, defaults.PlanFileName),
		filepath.Join(project.Dir, defaults.StateFileName),
	)
	planProject, err := repo.ReadPlan()
	if err != nil {
		return nil, failLivePreflight("GPU ceiling", "repair the disposable plan, then re-run preflight")
	}
	stateProject, err := repo.ReadState()
	if err != nil {
		return nil, failLivePreflight("GPU ceiling", "repair the disposable state or recreate the project, then re-run preflight")
	}
	instanceType := config.InstanceType
	if instanceType == "" {
		instanceType = livePreflightInstanceType
	}
	if deps.CapacityRetryBaseline != nil {
		// Count the original pending CREATEs. Strict CLI preflight still reads the real files.
		stateProject, err = deps.CapacityRetryBaseline(planProject, stateProject)
		if err != nil {
			return nil, err
		}
	}
	gpuSummary, err := summarizeCampaignGPUPlan(planProject, stateProject, instanceType, config.BuildTypes, config.ServingID)
	if err != nil {
		return nil, err
	}
	if gpuSummary.MaximumInstances != config.MaxGPUInstances {
		return nil, failLivePreflight("GPU ceiling", "set LVX_E2E_AWS_MAX_GPU_INSTANCES to the reviewed plan maximum, or reduce the plan before any deploy")
	}
	if gpuSummary.ImageBuildWorkers > 0 && !config.RequireDockerHubToken {
		return nil, failLivePreflight("Docker Hub credential declaration", "set LVX_E2E_AWS_REQUIRE_DOCKER_HUB_TOKEN=1 for image-build rows")
	}

	if err := checkLiveSourceClean(ctx, deps.Process, config.SourceRoot); err != nil {
		return nil, err
	}
	planned := map[string]int{}
	if config.BuildTypes != nil {
		for _, typ := range config.BuildTypes {
			planned[typ]++
		}
	} else if config.MaxGPUInstances > 0 {
		planned[instanceType] = gpuSummary.MaximumInstances
	}
	for typ := range planned {
		if err := checkLiveInstanceTypeOffering(ctx, deps.Process, project.Profile, project.Region, typ); err != nil {
			return nil, err
		}
	}
	if config.MaxGVTvCPUs > 0 {
		if len(planned) == 0 {
			planned[instanceType] = 0
		}
		capacity, err := liveGVTCapacity(ctx, deps.Process, project, planned)
		if err != nil {
			return nil, err
		}
		if err := capacity.check(planned, config.MaxGVTvCPUs); err != nil {
			return nil, err
		}
	}

	candidateResult := deps.RunCandidate(ctx)
	if candidateResult == nil || candidateResult.ExitCode != 0 || candidateResult.Err != nil {
		return nil, failLivePreflight("LVX cloud readiness", "run the frozen candidate's `lvx preflight --strict` in the disposable project and resolve every NOT READY or warning before retrying")
	}
	for _, marker := range []string{"Automation Role", "Identity", "Project Account", "Result: READY"} {
		if !strings.Contains(candidateResult.Output, marker) {
			return nil, failLivePreflight("LVX cloud readiness", "run the frozen candidate's `lvx preflight --strict` and confirm automation role, identity, project account, and READY checks are present")
		}
	}
	if config.RequireStagingQuota && !strings.Contains(candidateResult.Output, ec2quota.FamilyStandard.QuotaName()) {
		return nil, failLivePreflight("EC2 quota", "confirm Standard vCPU demand for the CPU staging worker")
	}
	if gpuSummary.PendingGPUInstances > 0 && !strings.Contains(candidateResult.Output, ec2quota.FamilyGVT.QuotaName()) {
		return nil, failLivePreflight("EC2 quota", "ensure pending GPU work is present in the plan, then run `lvx preflight --strict` and resolve the G and VT On-Demand vCPU quota row")
	}

	checks := []livePreflightCheck{
		{Name: "Disposable project", Detail: "plan/state identity, unique name, bootstrap binding, region, and profile match"},
		{Name: "Source checkout", Detail: "tracked and untracked worktree state is clean"},
		{Name: "Credential prerequisites", Detail: "required credential variables are present; values were not inspected or printed"},
		{Name: "GPU ceiling", Detail: fmt.Sprintf("reviewed maximum is %d GPU instance(s)", config.MaxGPUInstances)},
		{Name: "LVX cloud readiness", Detail: "operator session, automation role, account, and applicable quota checks are ready"},
	}
	for typ := range planned {
		checks = append(checks, livePreflightCheck{Name: "EC2 offering", Detail: typ + " is offered in the approved region"})
	}
	if config.ExpectedDNSZone != "" {
		checks = append(checks, livePreflightCheck{Name: "DNS control", Detail: "operator confirmed access to the approved non-production zone"})
	}
	return checks, nil
}

func validateLiveWorkspace(sourceRoot, projectDir, projectID, projectName string) error {
	sourceRoot, err := filepath.Abs(sourceRoot)
	if err != nil {
		return failLivePreflight("source checkout", "run preflight from a valid LVX source checkout")
	}
	projectDir, err = filepath.Abs(projectDir)
	if err != nil {
		return failLivePreflight("disposable project directory", "set LVX_E2E_AWS_PROJECT_DIR to the approved project under .lvx-deploy/live")
	}
	liveRoot := filepath.Join(sourceRoot, defaults.LocalConfigDir, "live")
	rel, err := filepath.Rel(liveRoot, projectDir)
	if err != nil || rel == "." || rel == "" || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) || strings.Contains(rel, string(filepath.Separator)) {
		return failLivePreflight("disposable project directory", "move or recreate the project under the checkout's ignored .lvx-deploy/live directory")
	}
	info, err := os.Lstat(projectDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return failLivePreflight("disposable project directory", "use a real, existing directory under .lvx-deploy/live, not a symlink")
	}
	entries, err := os.ReadDir(projectDir)
	if err != nil {
		return failLivePreflight("disposable project directory", "make the approved project directory readable and retry")
	}
	for _, entry := range entries {
		switch entry.Name() {
		case defaults.PlanFileName, defaults.StateFileName, defaults.LocalConfigDir, ".gitignore":
			continue
		default:
			return failLivePreflight("clean project directory", "remove or privately relocate unexpected files from the disposable project directory, leaving only plan, state, .gitignore, and .lvx-deploy/{local.yaml,mutation.lock}")
		}
	}
	localDir := filepath.Join(projectDir, defaults.LocalConfigDir)
	if localEntries, err := os.ReadDir(localDir); err == nil {
		for _, entry := range localEntries {
			if (entry.Name() != filepath.Base(defaults.LocalConfigRelPath) && entry.Name() != filepath.Base(defaults.MutationLockRelPath)) || entry.IsDir() {
				return failLivePreflight("clean project directory", "remove or privately relocate unexpected files from the disposable project's .lvx-deploy directory, leaving only local.yaml and mutation.lock")
			}
		}
	} else if !os.IsNotExist(err) {
		return failLivePreflight("clean project directory", "make the disposable project's .lvx-deploy directory readable and retry")
	}

	liveEntries, err := os.ReadDir(liveRoot)
	if err != nil {
		return failLivePreflight("unique project name", "make the checkout's .lvx-deploy/live directory readable and retry")
	}
	for _, entry := range liveEntries {
		if !entry.IsDir() {
			continue
		}
		candidateDir := filepath.Join(liveRoot, entry.Name())
		if candidateDir == projectDir {
			continue
		}
		repo := repository.NewWithPaths(filepath.Join(candidateDir, defaults.PlanFileName), filepath.Join(candidateDir, defaults.StateFileName))
		candidate, err := repo.ReadPlan()
		if err != nil {
			continue
		}
		if candidate.ID == projectID || candidate.Name == projectName {
			return failLivePreflight("unique project name", "remove or rename the duplicate disposable project directory before running live work")
		}
	}
	return nil
}

func summarizeLiveGPUPlan(planProject plantypes.Project, stateProject state.Project, requiredInstanceType string) (liveGPUPlanSummary, error) {
	return summarizeApprovedGPUPlan(planProject, stateProject, requiredInstanceType, nil)
}

func summarizeApprovedGPUPlan(planProject plantypes.Project, stateProject state.Project, requiredInstanceType string, builds map[string]string) (liveGPUPlanSummary, error) {
	return summarizeCampaignGPUPlan(planProject, stateProject, requiredInstanceType, builds, "")
}

func summarizeCampaignGPUPlan(planProject plantypes.Project, stateProject state.Project, requiredInstanceType string, builds map[string]string, serving string) (liveGPUPlanSummary, error) {
	if serving != "" {
		if len(builds) != 1 || len(planProject.Services) != 1 || len(stateProject.Services) != 1 || planProject.Services[0].ID != serving || stateProject.Services[0].ID != serving || planProject.Services[0].OnDeploy != "" || stateProject.Services[0].Status != state.ServiceStatusActive || stateProject.ActiveDeployment != nil {
			return liveGPUPlanSummary{}, fmt.Errorf("pipeline requires one unchanged active service")
		}
	} else if builds != nil && (len(builds) == 0 || len(planProject.Services)+len(stateProject.Services) != 0) {
		return liveGPUPlanSummary{}, fmt.Errorf("build preflight requires only the approved images")
	}
	seen := make(map[string]bool)
	stateImages := make(map[string]state.Image, len(stateProject.Images))
	for _, image := range stateProject.Images {
		stateImages[image.ID] = image
	}
	stateServices := make(map[string]state.Service, len(stateProject.Services))
	for _, service := range stateProject.Services {
		stateServices[service.ID] = service
	}

	summary := liveGPUPlanSummary{}
	for _, image := range planProject.Images {
		if image.OnDeploy == common.ActionDelete {
			continue
		}
		stateImage, present := stateImages[image.ID]
		pending := !present || stateImage.Status != state.ImageStatusReady || image.OnDeploy == common.ActionCreate || image.OnDeploy == common.ActionUpdate
		if !pending {
			continue
		}
		instanceType := strings.TrimSpace(image.InstanceType)
		gpuCount := 0
		if image.Resolved != nil && image.Resolved.GPU != nil {
			if resolvedType := strings.TrimSpace(image.Resolved.GPU.InstanceType); resolvedType != "" {
				instanceType = resolvedType
			}
			gpuCount = image.Resolved.GPU.Count
		}
		want := requiredInstanceType
		if builds != nil {
			want = builds[image.ID]
			if want == "" || image.InstanceType != want || seen[image.ID] || image.OnDeploy != common.ActionCreate || present {
				return summary, fmt.Errorf("unapproved or repeated pending campaign image")
			}
			seen[image.ID] = true
		}
		if instanceType != want || gpuCount != 1 {
			return summary, failLivePreflight("GPU plan", "use only the approved "+want+" single-GPU image-build path for this row")
		}
		summary.ImageBuildWorkers++
		summary.PendingGPUInstances++
	}

	for _, service := range planProject.Services {
		if service.OnDeploy == common.ActionDelete {
			continue
		}
		if strings.TrimSpace(service.InstanceType) != requiredInstanceType || service.GPU == nil || service.GPU.Count != 1 {
			return summary, failLivePreflight("GPU plan", "use only the approved "+requiredInstanceType+" single-GPU service path for this row")
		}
		stateService, present := stateServices[service.ID]
		var reconciled *state.ServiceReconciledScaling
		if present && stateService.AWS != nil {
			reconciled = stateService.AWS.ReconciledScaling
		}
		target := servicescaling.DeployNorm(service.Scaling, reconciled)
		capacity := int(target.Max)
		priorMax := 0
		if reconciled != nil {
			priorMax = reconciled.MaxInstances
			if priorMax > capacity {
				capacity = priorMax
			}
		}
		summary.ServiceInstances += capacity
		if !present || stateService.Status != state.ServiceStatusActive || service.OnDeploy == common.ActionCreate {
			summary.PendingGPUInstances += int(target.Max)
		} else if int(target.Max) > priorMax {
			summary.PendingGPUInstances += int(target.Max) - priorMax
		}
	}
	if len(seen) != len(builds) {
		return summary, fmt.Errorf("missing approved campaign build")
	}
	if serving != "" && (summary.ServiceInstances != 1 || summary.PendingGPUInstances != 1 || summary.ImageBuildWorkers != 1) {
		return summary, fmt.Errorf("pipeline requires one running GPU and exactly one pending worker")
	}
	summary.MaximumInstances = summary.ImageBuildWorkers + summary.ServiceInstances
	return summary, nil
}

func checkLiveSourceClean(ctx context.Context, runner liveProcessRunner, sourceRoot string) error {
	output, err := runner.Run(ctx, "git", "-C", sourceRoot, "status", "--porcelain")
	if err != nil || strings.TrimSpace(string(output)) != "" {
		return failLivePreflight("clean source checkout", "commit or deliberately remove every tracked and untracked source change, then rebuild the frozen candidate and retry")
	}
	return nil
}

// checkLiveGVTvCPUCeiling counts every pending or running G/VT instance in the
// account. It deliberately counts Spot instances too: overcounting is safer
// than allowing another workload to consume the qualification's headroom.
// It conservatively adds the complete planned maximum to existing usage; this
// can block a recheck while the project's own instances are already running.
func checkLiveGVTvCPUCeiling(ctx context.Context, runner liveProcessRunner, project liveAWSProject, instanceType string, plannedInstances, ceiling int) error {
	planned := map[string]int{instanceType: plannedInstances}
	capacity, err := liveGVTCapacity(ctx, runner, project, planned)
	if err != nil {
		return err
	}
	return capacity.check(planned, ceiling)
}

type liveGVTUsage struct {
	used  int
	vcpus map[string]int
}

func (c liveGVTUsage) check(planned map[string]int, ceiling int) error {
	total := c.used
	for typ, count := range planned {
		if c.vcpus[typ] <= 0 || count < 0 {
			return fmt.Errorf("missing G/VT worker capacity")
		}
		total += c.vcpus[typ] * count
	}
	if total > ceiling {
		return failLivePreflight("G/VT vCPU ceiling", fmt.Sprintf("account usage plus planned capacity exceeds the approved %d vCPU ceiling; reduce demand or wait for capacity to be released", ceiling))
	}
	return nil
}

func liveGVTCapacity(ctx context.Context, runner liveProcessRunner, project liveAWSProject, planned map[string]int) (liveGVTUsage, error) {
	commonArgs := []string{"--region", project.Region, "--profile", project.Profile, "--output", "json", "--no-cli-pager"}
	args := append([]string{"ec2", "describe-instances", "--filters", "Name=instance-state-name,Values=pending,running"}, commonArgs...)
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		return liveGVTUsage{}, failLivePreflight("G/VT vCPU ceiling", "check account-wide pending and running instances in the approved region and retry")
	}
	var instances struct {
		Reservations []struct {
			Instances []struct {
				InstanceType string `json:"InstanceType"`
			} `json:"Instances"`
		} `json:"Reservations"`
	}
	if json.Unmarshal(output, &instances) != nil || instances.Reservations == nil {
		return liveGVTUsage{}, failLivePreflight("G/VT vCPU ceiling", "obtain a complete JSON instance inventory before launch")
	}
	counts := map[string]int{}
	for typ := range planned {
		counts[typ] = 0
	}
	for _, reservation := range instances.Reservations {
		for _, instance := range reservation.Instances {
			if strings.TrimSpace(instance.InstanceType) == "" {
				return liveGVTUsage{}, failLivePreflight("G/VT vCPU ceiling", "resolve the instance with missing type metadata before launch")
			}
			family, ok := ec2quota.FamilyFromInstanceType(instance.InstanceType)
			if !ok || family != ec2quota.FamilyGVT {
				continue
			}
			counts[instance.InstanceType]++
		}
	}
	types := make([]string, 0, len(counts))
	for instanceType := range counts {
		types = append(types, instanceType)
	}
	sort.Strings(types)
	args = append([]string{"ec2", "describe-instance-types", "--instance-types"}, types...)
	args = append(args, commonArgs...)
	output, err = runner.Run(ctx, "aws", args...)
	if err != nil {
		return liveGVTUsage{}, failLivePreflight("G/VT vCPU ceiling", "retrieve EC2 instance type metadata and retry")
	}
	var metadata struct {
		Types []struct {
			InstanceType string `json:"InstanceType"`
			VCPUInfo     struct {
				DefaultVCPUs int `json:"DefaultVCpus"`
			} `json:"VCpuInfo"`
		} `json:"InstanceTypes"`
	}
	if json.Unmarshal(output, &metadata) != nil {
		return liveGVTUsage{}, failLivePreflight("G/VT vCPU ceiling", "retrieve valid EC2 instance type metadata and retry")
	}
	vcpus := make(map[string]int, len(metadata.Types))
	for _, info := range metadata.Types {
		if _, exists := vcpus[info.InstanceType]; exists {
			return liveGVTUsage{}, fmt.Errorf("duplicate EC2 type metadata")
		}
		vcpus[info.InstanceType] = info.VCPUInfo.DefaultVCPUs
	}
	usage := 0
	for typ, count := range counts {
		if vcpus[typ] <= 0 {
			return liveGVTUsage{}, failLivePreflight("G/VT vCPU ceiling", "resolve missing vCPU metadata for every running and planned G/VT type before launch")
		}
		usage += count * vcpus[typ]
	}
	return liveGVTUsage{usage, vcpus}, nil
}

func checkLiveInstanceTypeOffering(ctx context.Context, runner liveProcessRunner, profile, region, instanceType string) error {
	args := []string{
		"ec2",
		"describe-instance-type-offerings",
		"--location-type",
		"region",
		"--filters",
		"Name=instance-type,Values=" + instanceType,
		"--region",
		region,
		"--profile",
		profile,
		"--output",
		"json",
		"--no-cli-pager",
	}
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		return failLivePreflight("EC2 offering", "refresh the approved AWS SSO session, then retry the "+instanceType+" offering check in the approved region")
	}
	var decoded struct {
		Offerings []struct {
			InstanceType string `json:"InstanceType"`
		} `json:"InstanceTypeOfferings"`
	}
	if err := json.Unmarshal(output, &decoded); err != nil {
		return failLivePreflight("EC2 offering", "run the AWS CLI offering check with JSON output and retry preflight")
	}
	for _, offering := range decoded.Offerings {
		if offering.InstanceType == instanceType {
			return nil
		}
	}
	return failLivePreflight("EC2 offering", "wait for or request "+instanceType+" availability in the approved region; do not substitute region or hardware inside this row")
}

func livePreflightSourceRoot() (string, error) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		return "", err
	}
	return root, nil
}

func liveCandidatePreflightRunner(helper *TestHelper) func(context.Context) *CmdResult {
	return func(ctx context.Context) *CmdResult {
		commandCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		return helper.RunLiveContext(commandCtx, "preflight", "--strict", "--timeout", "90s")
	}
}
