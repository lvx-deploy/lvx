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
	"bytes"
	"context"
	"fmt"
	"lvx-deploy/internal/defaults"
	idUtil "lvx-deploy/internal/id"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

var (
	e2eBinOnce sync.Once
	e2eBinPath string
	e2eBinErr  error
)

func ensureE2EBinary() (string, error) {
	e2eBinOnce.Do(func() {
		e2eBinPath = filepath.Join(os.TempDir(), "lvx-deploy-e2e-test.bin")
		e2eBinErr = exec.Command("go", "build", "-o", e2eBinPath, "../../main.go").Run()
	})
	return e2eBinPath, e2eBinErr
}

// TestHelper provides utilities for E2E tests
type TestHelper struct {
	t       *testing.T
	tempDir string
	binPath string
}

// NewTestHelper creates a new test helper with a temporary directory
func NewTestHelper(t *testing.T) *TestHelper {
	t.Helper()

	tempDir := t.TempDir()

	binPath, err := ensureE2EBinary()
	if err != nil {
		t.Fatalf("Failed to build binary: %v", err)
	}

	return &TestHelper{
		t:       t,
		tempDir: tempDir,
		binPath: binPath,
	}
}

// Run executes LVX Deploy with the given arguments in the temp directory
func (h *TestHelper) Run(args ...string) *CmdResult {
	h.t.Helper()
	return h.runWithEnv(context.Background(), nil, "", false, args...)
}

// RunWithEnv executes LVX Deploy with extra environment variables set for the subprocess.
func (h *TestHelper) RunWithEnv(extraEnv []string, args ...string) *CmdResult {
	h.t.Helper()
	return h.runWithEnv(context.Background(), extraEnv, "", false, args...)
}

// RunWithStdin executes LVX Deploy with stdin wired for interactive confirms.
func (h *TestHelper) RunWithStdin(stdin string, args ...string) *CmdResult {
	h.t.Helper()
	return h.runWithEnv(context.Background(), nil, stdin, false, args...)
}

// RunWithStdinEnv executes LVX Deploy with extra env and stdin (e.g. plan-mutate confirms).
func (h *TestHelper) RunWithStdinEnv(extraEnv []string, stdin string, args ...string) *CmdResult {
	h.t.Helper()
	return h.runWithEnv(context.Background(), extraEnv, stdin, false, args...)
}

// RunDeploy runs lvx deploy with LVX_E2E_STUB_AWS=1 for offline session tests.
func (h *TestHelper) RunDeploy(args ...string) *CmdResult {
	h.t.Helper()
	return h.runWithEnv(context.Background(), []string{defaults.E2EStubAWSEnv + "=1"}, "", false, append([]string{"deploy"}, args...)...)
}

// RunLive runs lvx against real AWS and clears every offline AWS stub.
func (h *TestHelper) RunLive(args ...string) *CmdResult {
	h.t.Helper()
	return h.runWithEnv(context.Background(), nil, "", true, args...)
}

// RunLiveContext runs a live command with a caller-provided deadline.
func (h *TestHelper) RunLiveContext(ctx context.Context, args ...string) *CmdResult {
	h.t.Helper()
	return h.runWithEnv(ctx, nil, "", true, args...)
}

// RunLiveContextAttached runs a live command with stdin held open. This keeps
// interactive deploy watches attached until they reach a terminal state rather
// than treating immediate stdin EOF as an operator detach request.
func (h *TestHelper) RunLiveContextAttached(ctx context.Context, args ...string) *CmdResult {
	h.t.Helper()
	return h.runWithEnvOptions(ctx, nil, "", true, true, args...)
}

// RunLiveContextDetachAfter runs a live command with stdin held open until all
// output markers have appeared, then sends SIGINT to exercise Ctrl+C detach.
func (h *TestHelper) RunLiveContextDetachAfter(ctx context.Context, markers []string, args ...string) *CmdResult {
	h.t.Helper()
	if len(markers) == 0 {
		return &CmdResult{ExitCode: -1, Err: fmt.Errorf("detach output markers are required")}
	}

	cmd := exec.CommandContext(ctx, h.binPath, args...)
	cmd.Dir = h.tempDir
	cmd.Env = commandEnv(os.Environ(), true, nil)
	stdinRead, stdinWrite, err := os.Pipe()
	if err != nil {
		return &CmdResult{ExitCode: -1, Err: fmt.Errorf("open detach stdin: %w", err)}
	}
	defer stdinWrite.Close()
	cmd.Stdin = stdinRead
	output := newOutputMarkerBuffer(markers)
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		stdinRead.Close()
		return &CmdResult{ExitCode: -1, Err: err}
	}
	stdinRead.Close()

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-output.ready:
		if signalErr := cmd.Process.Signal(os.Interrupt); signalErr != nil {
			_ = stdinWrite.Close()
			<-done
			return &CmdResult{Output: output.String(), ExitCode: -1, Err: fmt.Errorf("send detach interrupt: %w", signalErr)}
		}
		_ = stdinWrite.Close()
		err = <-done
	case err = <-done:
		_ = stdinWrite.Close()
	case <-ctx.Done():
		_ = stdinWrite.Close()
		err = <-done
	}

	exitCode := -1
	if cmd.ProcessState != nil {
		exitCode = cmd.ProcessState.ExitCode()
	}
	return &CmdResult{Output: output.String(), ExitCode: exitCode, Err: err}
}

type outputMarkerBuffer struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	markers []string
	ready   chan struct{}
	once    sync.Once
}

func newOutputMarkerBuffer(markers []string) *outputMarkerBuffer {
	return &outputMarkerBuffer{
		markers: append([]string(nil), markers...),
		ready:   make(chan struct{}),
	}
}

func (b *outputMarkerBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	n, err := b.buf.Write(p)
	text := b.buf.String()
	complete := true
	for _, marker := range b.markers {
		if marker == "" || !strings.Contains(text, marker) {
			complete = false
			break
		}
	}
	b.mu.Unlock()
	if complete {
		b.once.Do(func() { close(b.ready) })
	}
	return n, err
}

func (b *outputMarkerBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (h *TestHelper) runWithEnv(ctx context.Context, extraEnv []string, stdin string, live bool, args ...string) *CmdResult {
	return h.runWithEnvOptions(ctx, extraEnv, stdin, live, false, args...)
}

func (h *TestHelper) runWithEnvOptions(ctx context.Context, extraEnv []string, stdin string, live, holdStdinOpen bool, args ...string) *CmdResult {
	h.t.Helper()

	cmd := exec.CommandContext(ctx, h.binPath, args...)
	cmd.Dir = h.tempDir
	var stdinRead, stdinWrite *os.File
	if holdStdinOpen {
		var err error
		stdinRead, stdinWrite, err = os.Pipe()
		if err != nil {
			return &CmdResult{ExitCode: -1, Err: fmt.Errorf("open attached stdin: %w", err)}
		}
		defer stdinRead.Close()
		defer stdinWrite.Close()
		cmd.Stdin = stdinRead
	} else if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	cmd.Env = commandEnv(os.Environ(), live, extraEnv)

	output, err := cmd.CombinedOutput()
	exitCode := -1
	if cmd.ProcessState != nil {
		exitCode = cmd.ProcessState.ExitCode()
	}

	return &CmdResult{
		Output:   string(output),
		ExitCode: exitCode,
		Err:      err,
	}
}

func commandEnv(base []string, live bool, extra []string) []string {
	overrides := append([]string{"LVX_COMMUNITY_OFFLINE=1"}, extra...)
	if live {
		overrides = append(overrides,
			defaults.E2EStubAWSEnv+"=",
			defaults.E2EStubEC2OfferingsEnv+"=",
		)
	} else {
		overrides = append(overrides, defaults.E2EStubEC2OfferingsEnv+"=1")
	}

	values := make(map[string]string, len(base)+len(overrides))
	order := make([]string, 0, len(base)+len(overrides))
	set := func(entry string) {
		key, value, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			return
		}
		if _, exists := values[key]; !exists {
			order = append(order, key)
		}
		values[key] = value
	}
	for _, entry := range base {
		set(entry)
	}
	for _, entry := range overrides {
		set(entry)
	}
	result := make([]string, 0, len(order))
	for _, key := range order {
		result = append(result, key+"="+values[key])
	}
	return result
}

// CmdResult holds the result of a command execution
type CmdResult struct {
	Output   string
	ExitCode int
	Err      error
}

// AssertSuccess asserts the command succeeded
func (r *CmdResult) AssertSuccess(t *testing.T) *CmdResult {
	t.Helper()
	if r.Err != nil && r.ExitCode != 0 {
		t.Fatalf("Expected command to succeed, got exit code %d:\n%s", r.ExitCode, r.Output)
	}
	return r
}

// AssertFailed asserts the command failed with a non-zero exit code.
func (r *CmdResult) AssertFailed(t *testing.T) *CmdResult {
	t.Helper()
	return r.AssertExitCode(t, 1)
}

// AssertExitCode asserts the process exit code (CI contract for validation / blocked deploy).
func (r *CmdResult) AssertExitCode(t *testing.T, want int) *CmdResult {
	t.Helper()
	if r.ExitCode != want {
		t.Fatalf("exit code = %d, want %d:\n%s", r.ExitCode, want, r.Output)
	}
	if want != 0 && r.Err == nil {
		t.Fatalf("expected non-zero exit to return exec error, got nil:\n%s", r.Output)
	}
	return r
}

// AssertContains asserts the output contains the given substring
func (r *CmdResult) AssertContains(t *testing.T, substr string) *CmdResult {
	t.Helper()
	if !strings.Contains(r.Output, substr) {
		t.Errorf("Expected output to contain %q, got:\n%s", substr, r.Output)
	}
	return r
}

// AssertNotContains asserts the output does not contain the given substring
func (r *CmdResult) AssertNotContains(t *testing.T, substr string) *CmdResult {
	t.Helper()
	if strings.Contains(r.Output, substr) {
		t.Errorf("Expected output to not contain %q, got:\n%s", substr, r.Output)
	}
	return r
}

// PlanFileExists checks if lvx-plan.yaml exists in the temp directory
func (h *TestHelper) PlanFileExists() bool {
	planPath := filepath.Join(h.tempDir, defaults.PlanFileName)
	_, err := os.Stat(planPath)
	return err == nil
}

// ReadPlanFile reads the contents of lvx-plan.yaml
func (h *TestHelper) ReadPlanFile() string {
	h.t.Helper()
	planPath := filepath.Join(h.tempDir, defaults.PlanFileName)
	content, err := os.ReadFile(planPath)
	if err != nil {
		h.t.Fatalf("Failed to read plan file: %v", err)
	}
	return string(content)
}

// ExtractIDFromOutput extracts a component ID from command output
// Looks for patterns like "mdl-xxxxx", "srv-xxxxx", "ept-xxxxx", "key-xxxxx"
func (h *TestHelper) ExtractIDFromOutput(output string) string {
	h.t.Helper()

	suffix := fmt.Sprintf("%d", idUtil.SuffixLength)
	prefixes := strings.Join([]string{
		idUtil.ProjectIDPrefix,
		idUtil.ModelIDPrefix,
		idUtil.ImageIDPrefix,
		idUtil.ServiceIDPrefix,
		idUtil.EndpointIDPrefix,
		idUtil.KeyIDPrefix,
	}, "|")
	re := regexp.MustCompile(`(` + prefixes + `)-[a-z0-9]{` + suffix + `}`)
	match := re.FindString(output)
	return match
}

// ExtractIDWithPrefix returns the first component ID in output with the given prefix (e.g. img-, mdl-).
func (h *TestHelper) ExtractIDWithPrefix(output, prefix string) string {
	h.t.Helper()
	for _, id := range h.ExtractAllIDsFromOutput(output) {
		if strings.HasPrefix(id, prefix+"-") {
			return id
		}
	}
	return ""
}

// ExtractAllIDsFromOutput returns every component ID in output (first occurrence order preserved).
func (h *TestHelper) ExtractAllIDsFromOutput(output string) []string {
	h.t.Helper()
	suffix := fmt.Sprintf("%d", idUtil.SuffixLength)
	prefixes := strings.Join([]string{
		idUtil.ProjectIDPrefix,
		idUtil.ModelIDPrefix,
		idUtil.ImageIDPrefix,
		idUtil.ServiceIDPrefix,
		idUtil.EndpointIDPrefix,
		idUtil.KeyIDPrefix,
	}, "|")
	re := regexp.MustCompile(`(` + prefixes + `)-[a-z0-9]{` + suffix + `}`)
	return re.FindAllString(output, -1)
}

// ExtractProjectIDFromPlan reads the project id from lvx-plan.yaml.
func (h *TestHelper) ExtractProjectIDFromPlan() string {
	h.t.Helper()
	re := regexp.MustCompile(`(?m)^id: (` + idUtil.ProjectIDPrefix + `-[a-z0-9]{` + fmt.Sprintf("%d", idUtil.SuffixLength) + `})`)
	match := re.FindStringSubmatch(h.ReadPlanFile())
	if len(match) != 2 {
		h.t.Fatalf("project id not found in plan:\n%s", h.ReadPlanFile())
	}
	return match[1]
}

// InitProject runs project init with defaults for e2e scenarios.
func (h *TestHelper) InitProject(name, region string) *CmdResult {
	h.t.Helper()
	return h.Run("project", "init", "--name", name, "--region", region)
}

// injectImageIntoPlan appends a minimal image entry to lvx-plan.yaml for service tests.
// modelID may be empty to use a placeholder ref (no model staging in plan).
func (h *TestHelper) injectImageIntoPlan(t *testing.T, imageID, name, modelID string) {
	t.Helper()
	if modelID == "" {
		modelID = "mdl-placeholder"
	}
	planPath := filepath.Join(h.tempDir, defaults.PlanFileName)
	content, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("injectImageIntoPlan: read plan: %v", err)
	}

	entry := fmt.Sprintf(
		"  - id: %s\n    name: %s\n    on_deploy: CREATE\n    meta:\n      created_at: \"2026-01-01T00:00:00Z\"\n    model_id: %s\n    instance_type: g5.xlarge\n    resolved:\n      fingerprint: sha256:e2etest\n      architecture: x86_64\n      accelerator: nvidia\n      gpu:\n        instance_type: g5.xlarge\n        count: 1\n        memory_mib: 22888\n        vcpu: 4\n      runtime:\n        type: vllm\n        tag: v0.31.0\n",
		imageID, name, modelID,
	)

	body := string(content)
	updated := strings.Replace(body, "images: []", "images:\n"+entry, 1)
	if updated == body {
		updated = strings.Replace(body, "images:\n", "images:\n"+entry, 1)
	}
	if updated == body {
		t.Fatalf("injectImageIntoPlan: could not find images section in plan")
	}
	if err := os.WriteFile(planPath, []byte(updated), 0644); err != nil {
		t.Fatalf("injectImageIntoPlan: write plan: %v", err)
	}
}

// writeActiveState seeds lvx-state.yaml so plan treats a service as deployed (ACTIVE).
func (h *TestHelper) writeActiveService(t *testing.T, projectID, serviceID, imageID string) {
	h.writeActiveServiceScaling(t, projectID, serviceID, imageID, 0, 0, 0)
}

// writeActiveServiceScaling seeds lvx-state.yaml with optional reconciled ASG capacity for scaling plan tests.
func (h *TestHelper) writeActiveServiceScaling(t *testing.T, projectID, serviceID, imageID string, minInstances, maxInstances int, concurrencyTarget float64) {
	t.Helper()
	statePath := filepath.Join(h.tempDir, defaults.StateFileName)
	awsBlock := ""
	if minInstances > 0 && maxInstances > 0 {
		awsBlock = fmt.Sprintf(`    aws:
      reconciled_scaling:
        min_instances: %d
        max_instances: %d
        concurrency_target: %g
      deploy_journal:
        resources:
          aws.service.asg:
            name: lvx-asg-%s
`, minInstances, maxInstances, concurrencyTarget, serviceID)
	}
	body := fmt.Sprintf(`id: %s
services:
  - id: %s
    status: ACTIVE
%s
images:
  - id: %s
    status: READY
    instance_type: g5.xlarge
    build:
      destination:
        ami_id: ami-0123456789abcdef0
        fingerprint: sha256:e2etest
        container_port: 8000
        listen_port: 8080
        container_health_path: /health
        launch_command: docker start lvx-srv
meta:
  created_at: "2026-01-01T00:00:00Z"
`, projectID, serviceID, awsBlock, imageID)
	if err := os.WriteFile(statePath, []byte(body), 0644); err != nil {
		t.Fatalf("writeActiveService: %v", err)
	}
}

// injectModelIntoPlanYAML appends a model entry directly into lvx-plan.yaml,
// bypassing the HuggingFace API resolution performed by `lvx model add`.
func (h *TestHelper) injectModelIntoPlanYAML(t *testing.T, modelID, name, ref string) {
	t.Helper()
	planPath := filepath.Join(h.tempDir, defaults.PlanFileName)
	f, err := os.OpenFile(planPath, os.O_RDWR, 0644)
	if err != nil {
		t.Fatalf("injectModelIntoPlanYAML: open plan file: %v", err)
	}
	defer f.Close()

	content, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("injectModelIntoPlanYAML: read plan file: %v", err)
	}

	entry := fmt.Sprintf(
		"  - id: %s\n    on_deploy: CREATE\n    name: %s\n    ref: %s\n    meta:\n      created_at: \"2026-01-01T00:00:00Z\"\n",
		modelID, name, ref,
	)

	updated := strings.Replace(string(content), "models: []", "models:\n"+entry, 1)
	if updated == string(content) {
		// models list already has entries - insert at the start of the list
		updated = strings.Replace(string(content), "models:\n", "models:\n"+entry, 1)
	}
	if updated == string(content) {
		t.Fatalf("injectModelIntoPlanYAML: could not find models section in plan file")
	}

	if err := os.WriteFile(planPath, []byte(updated), 0644); err != nil {
		t.Fatalf("injectModelIntoPlanYAML: write plan file: %v", err)
	}
}

// setupImageServicePlan initializes a project, injects a launch image, and adds a service.
// Returns project id, image id, and service id.
func (h *TestHelper) setupImageServicePlan(t *testing.T) (projectID, imageID, serviceID string) {
	t.Helper()
	h.InitProject("e2e-graph", "us-west-2").AssertSuccess(t)
	imageID = idUtil.NewImageID()
	h.injectImageIntoPlan(t, imageID, "bundle", "")
	add := h.Run("service", "add", "bundle", "--name", "api", "--yes").AssertSuccess(t)
	serviceID = h.ExtractIDFromOutput(add.Output)
	if serviceID == "" {
		t.Fatal("missing service id from service add")
	}
	projectID = h.ExtractProjectIDFromPlan()
	return projectID, imageID, serviceID
}

// writeMinimalActiveState seeds lvx-state.yaml with an ACTIVE service (optional reconciled scaling).
func (h *TestHelper) writeMinimalActiveState(t *testing.T, projectID, serviceID, imageID string, minInstances, maxInstances int, concurrencyTarget float64) {
	t.Helper()
	h.writeActiveServiceScaling(t, projectID, serviceID, imageID, minInstances, maxInstances, concurrencyTarget)
}

// writeBootstrappedAWSState adds minimal bootstrap fields to lvx-state.yaml (merged with existing file).
func (h *TestHelper) writeBootstrappedAWSState(t *testing.T, projectID string) {
	t.Helper()
	statePath := filepath.Join(h.tempDir, defaults.StateFileName)
	body := fmt.Sprintf(`id: %s
provider:
  aws:
    account_id: "111122223333"
    automation_role_arn: arn:aws:iam::111122223333:role/LvxDeployAutomationRole-%s
    bootstrap_stack_name: lvx-%s-bootstrap
    bootstrap_template_version: "22"
meta:
  created_at: "2026-01-01T00:00:00Z"
`, projectID, projectID, projectID)
	if err := os.WriteFile(statePath, []byte(body), 0644); err != nil {
		t.Fatalf("writeBootstrappedAWSState: %v", err)
	}
}

// enableNetworkEdgeCreate sets network.edge enabled with on_deploy CREATE in lvx-plan.yaml.
func (h *TestHelper) enableNetworkEdgeCreate(t *testing.T) {
	t.Helper()
	planPath := filepath.Join(h.tempDir, defaults.PlanFileName)
	content, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("enableNetworkEdgeCreate: read plan: %v", err)
	}
	body := string(content)
	old := `  edge:
    enabled: false`
	newBlock := `  edge:
    enabled: true
    on_deploy: CREATE`
	if !strings.Contains(body, old) {
		t.Fatalf("enableNetworkEdgeCreate: expected default edge block in plan")
	}
	if err := os.WriteFile(planPath, []byte(strings.Replace(body, old, newBlock, 1)), 0644); err != nil {
		t.Fatalf("enableNetworkEdgeCreate: write plan: %v", err)
	}
}

// clearFoundationCreateIntent removes network.foundation on_deploy from lvx-plan.yaml so resume tests
// are not blocked by unrelated foundation create intent.
func (h *TestHelper) clearFoundationCreateIntent(t *testing.T) {
	t.Helper()
	planPath := filepath.Join(h.tempDir, defaults.PlanFileName)
	content, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("clearFoundationCreateIntent: read plan: %v", err)
	}
	body := string(content)
	updated := strings.Replace(body, "  foundation:\n    on_deploy: CREATE\n", "  foundation:\n", 1)
	if updated == body {
		t.Fatalf("clearFoundationCreateIntent: foundation on_deploy CREATE not found")
	}
	if err := os.WriteFile(planPath, []byte(updated), 0644); err != nil {
		t.Fatalf("clearFoundationCreateIntent: write plan: %v", err)
	}
}

// writeInFlightImageBuild seeds plan + state so img-build001 is BUILDING in state.
func (h *TestHelper) writeInFlightImageBuild(t *testing.T, projectID string) {
	t.Helper()
	imageID := "img-build001"
	h.injectImageIntoPlan(t, imageID, "bundle", "")
	h.clearFoundationCreateIntent(t)
	statePath := filepath.Join(h.tempDir, defaults.StateFileName)
	body := fmt.Sprintf(`id: %s
provider:
  aws:
    account_id: "111122223333"
    automation_role_arn: arn:aws:iam::111122223333:role/LvxDeployAutomationRole-%s
    storage:
      bucket_name: lvx-e2e-%s-storage
images:
  - id: %s
    status: BUILDING
    build:
      status: RUNNING
      worker:
        instance_id: i-e2ebuild
        status: RUNNING
network:
  status: FOUNDATION_READY
  aws:
    foundation:
      readiness:
        public_routing: ready
      vpc:
        id: vpc-e2etest
        status: READY
      igw:
        id: igw-e2etest
        status: READY
      az_count: 2
      subnets:
        - id: subnet-e2e1
          public: true
          status: READY
        - id: subnet-e2e2
          public: true
          status: READY
      route_tables:
        - id: rtb-e2e1
          public: true
          status: READY
meta:
  created_at: "2026-01-01T00:00:00Z"
`, projectID, projectID, projectID, imageID)
	if err := os.WriteFile(statePath, []byte(body), 0644); err != nil {
		t.Fatalf("writeInFlightImageBuild: %v", err)
	}
}
