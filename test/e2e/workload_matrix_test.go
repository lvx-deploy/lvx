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
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/catalog"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"lvx-deploy/internal/inferencefix"
	"lvx-deploy/internal/inferencepolicy"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

//go:embed testdata/workload_image_detach.sh
var workloadImageDetachFixture string

//go:embed testdata/workload_rate_limit.sh
var workloadRateLimitFixture string

//go:embed testdata/workload_key_rotation.sh
var workloadKeyRotationFixture string

//go:embed testdata/workload_cleanup_audit_failure.sh
var workloadCleanupAuditFailureFixture string

//go:embed testdata/workload_cleanup_scoped_discovery.sh
var workloadCleanupScopedDiscoveryFixture string

func TestWorkloadImageCapacityFailureRequiresMatchingModel(t *testing.T) {
	project := state.Project{Models: []state.Model{{Component: state.Component{ID: "mdl-test1234"}, Staging: state.ModelStaging{Error: &common.StagingError{Message: "EC2: InsufficientInstanceCapacity"}}}}}
	if !workloadImageCapacityBlocked(project, "mdl-test1234") {
		t.Fatal("capacity failure was not classified")
	}
	if workloadImageCapacityBlocked(project, "mdl-other123") || workloadImageCapacityBlocked(project, "") {
		t.Fatal("unrelated model classified as capacity blocked")
	}
	project.Models[0].Staging.Error.Message = "another error"
	if workloadImageCapacityBlocked(project, "mdl-test1234") {
		t.Fatal("unrelated error classified as capacity blocked")
	}
	project.Images = []state.Image{{ModelID: "mdl-test1234", Build: state.ImageBuild{Error: &common.StagingError{Message: "EC2: InsufficientInstanceCapacity"}}}}
	if !workloadImageCapacityBlocked(project, "mdl-test1234") || workloadImageCapacityBlocked(project, "mdl-other123") {
		t.Fatal("image-build capacity failure must match its model")
	}
}

func TestWorkloadMatrixSpecRequiresPinnedAndBoundedInputs(t *testing.T) {
	spec := workloadMatrixSpec{Row: workloadMatrixRows["regression"], Revision: strings.Repeat("a", 40), RuntimeDigest: "sha256:" + strings.Repeat("b", 64), MaxModelLen: 8192, MaxGVTvCPUs: 8, MaxGPUInstances: 1, SpendCeilingUSD: 50, Deadline: 4 * time.Hour, CleanupTimeout: time.Hour}
	if err := spec.validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*workloadMatrixSpec){
		func(s *workloadMatrixSpec) { s.Revision = "main" },
		func(s *workloadMatrixSpec) { s.RuntimeDigest = "latest" },
		func(s *workloadMatrixSpec) { s.Row.InstanceType = "g5.xlarge" },
		func(s *workloadMatrixSpec) { s.SpendCeilingUSD = 0 },
		func(s *workloadMatrixSpec) { s.CleanupTimeout = s.Deadline },
	} {
		bad := spec
		change(&bad)
		if err := bad.validate(); err == nil {
			t.Fatal("invalid workload accepted")
		}
	}
}

func TestLoadWorkloadRunConfigRequiresExplicitBounds(t *testing.T) {
	values := map[string]string{EnvE2EAWSWorkloadRow: "regression", EnvE2EAWSWorkloadRevision: workloadMatrixRows["regression"].Revision, EnvE2EAWSWorkloadDigest: "", EnvE2EAWSWorkloadCeiling: "50", EnvE2EAWSWorkloadHourly: "500", EnvE2EAWSWorkloadFixed: "1000", EnvE2EAWSWorkloadReserve: "1000", EnvE2EAWSMaxGVTvCPUs: "8", EnvE2EAWSMaxGPUInstances: "1", EnvE2EAWSWorkloadApprovedMinutes: "180", EnvE2EAWSWorkloadStarted: "2026-11-24T00:00:00Z", EnvE2EAWSWorkloadDeadline: "2026-11-24T03:00:00Z", EnvE2EAWSWorkloadCleanupMinutes: "60"}
	getenv := func(key string) string { return values[key] }
	spec, budget, err := loadWorkloadRunConfig(getenv)
	if err != nil || spec.Row.ID != "regression" || budget.CeilingCents != 5000 {
		t.Fatalf("spec=%+v budget=%+v err=%v", spec, budget, err)
	}
	values[EnvE2EAWSWorkloadRevision] = strings.Repeat("c", 40)
	if _, _, err = loadWorkloadRunConfig(getenv); err == nil {
		t.Fatal("conflicting revision accepted")
	}
	values[EnvE2EAWSWorkloadRevision] = ""
	values[EnvE2EAWSWorkloadDigest] = "sha256:" + strings.Repeat("d", 64)
	if _, _, err = loadWorkloadRunConfig(getenv); err == nil {
		t.Fatal("conflicting digest accepted")
	}
	values[EnvE2EAWSWorkloadDigest] = ""
	values[EnvE2EAWSWorkloadCeiling] = "none"
	if _, _, err = loadWorkloadRunConfig(getenv); err == nil {
		t.Fatal("unlimited spending accepted")
	}
	values[EnvE2EAWSWorkloadCeiling] = ""
	if _, _, err = loadWorkloadRunConfig(getenv); err == nil {
		t.Fatal("an omitted spending decision must not imply no ceiling")
	}
	values[EnvE2EAWSWorkloadCeiling] = "50"
	values[EnvE2EAWSWorkloadHourly] = "sensitive-input"
	_, _, err = loadWorkloadRunConfig(getenv)
	if err == nil || strings.Contains(err.Error(), "sensitive-input") {
		t.Fatalf("missing or unsafe error: %v", err)
	}
}

func TestWorkloadImageRequiresPinnedResolvedSettings(t *testing.T) {
	spec := workloadMatrixSpec{Row: workloadMatrixRows["regression"], Revision: strings.Repeat("a", 40), RuntimeDigest: "sha256:" + strings.Repeat("b", 64), MaxModelLen: 8192, MaxGVTvCPUs: 8, MaxGPUInstances: 1, SpendCeilingUSD: 50, Deadline: 4 * time.Hour, CleanupTimeout: time.Hour}
	image := plan.Image{Component: plan.Component{OnDeploy: common.ActionCreate}, InstanceType: spec.Row.InstanceType, Inference: plan.ImageInference{RuntimeArgs: workloadRuntimeArgs(8192, 0)}, Resolved: &plan.ImageResolution{Architecture: "x86_64", Accelerator: "nvidia", Fingerprint: "sha256:bundle", GPU: &plan.ImageGPU{Count: 1, InstanceType: spec.Row.InstanceType}, Inference: plan.ImageInference{RuntimeArgs: workloadRuntimeArgs(8192, 0)}, Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Tag: "v0.34.0", Digest: spec.RuntimeDigest}, Model: plan.ImageModelSnapshot{Source: common.ModelSource{Type: common.ModelSourceTypeHuggingFace, HuggingFace: &common.ModelSourceHuggingFace{RepoID: spec.Row.Model, Revision: spec.Revision, Config: &common.HFModelConfig{MaxModelLen: 32768}}}}}}
	if err := validateWorkloadImage(spec, image); err != nil {
		t.Fatal(err)
	}
	image.Resolved.Model.Source.HuggingFace.Revision = strings.Repeat("c", 40)
	if validateWorkloadImage(spec, image) == nil {
		t.Fatal("wrong revision accepted")
	}
}

// The 0.36.0 L4 comparison established a startup failure, but its cause is unknown.
func TestCandidateQualificationBuildFix(t *testing.T) {
	campaign, _, _, err := loadWorkloadCampaign("vllm-0.36.0.json")
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, row := range campaign.Rows {
		target := catalog.InferenceTarget{RepoID: row.Model, Revision: row.Revision, Runtime: plan.RuntimeTypeVLLM, Tag: campaign.RuntimeVersion, Digest: campaign.RuntimeDigest, InstanceType: row.InstanceType}
		matches := inferencefix.Matches(target, nil, inferencefix.BuiltIn())
		if row.ID == "general-g6" {
			seen = true
			if row.MaxModelLen != 8192 || row.MaxNumSeqs != 128 || len(matches) != 1 || matches[0].Kind != inferencefix.Exact || !matches[0].Automatic || !matches[0].Unclassified() || matches[0].Inference.RuntimeArgs["max-num-seqs"] != "128" {
				t.Fatalf("unexpected L4 settings: %+v", matches)
			}
		} else {
			for _, m := range matches {
				if m.Kind == inferencefix.Exact && m.Automatic {
					t.Fatalf("unexpected automatic fix on %s: %+v", row.ID, m)
				}
			}
		}
	}
	if !seen {
		t.Fatal("missing L4 comparison")
	}
}

func TestQualificationBuildFixes(t *testing.T) {
	campaign, _, _, err := loadWorkloadCampaign("vllm-0.34.0.json")
	if err != nil {
		t.Fatal(err)
	}
	fixes := inferencefix.BuiltIn()
	seen := map[string]bool{}
	for _, row := range campaign.Rows {
		target := catalog.InferenceTarget{RepoID: row.Model, Revision: row.Revision, Runtime: plan.RuntimeTypeVLLM, Tag: campaign.RuntimeVersion, Digest: campaign.RuntimeDigest, InstanceType: row.InstanceType}
		matches := inferencefix.Matches(target, nil, fixes)
		seen[row.ID] = true
		switch row.ID {
		case "general-g6":
			if len(matches) != 1 || matches[0].Kind != inferencefix.Exact || matches[0].Failure != inferencepolicy.MambaCache || matches[0].Inference.RuntimeArgs["max-num-seqs"] != strconv.Itoa(row.MaxNumSeqs) || row.MaxNumSeqs != 128 {
				t.Fatalf("missing L4 recovery: %+v", matches)
			}
		case "general-g5":
			if len(matches) != 1 || matches[0].Kind != inferencefix.DifferentInstance || row.MaxNumSeqs != 128 {
				t.Fatalf("G5 has no demonstrated scheduler failure: %+v", matches)
			}
		case "gemma":
			if len(matches) != 0 {
				t.Fatalf("unexpected tuning on the passing L40S: %+v", matches)
			}
			target.InstanceType = "g6.2xlarge"
			matches = inferencefix.Matches(target, nil, fixes)
			if len(matches) != 1 || matches[0].Kind != inferencefix.Exact || matches[0].Failure != inferencepolicy.KVCache || matches[0].Alternative != row.InstanceType || len(matches[0].Inference.RuntimeArgs) != 0 || matches[0].Mode() != "suggestion" {
				t.Fatalf("expected only a hardware suggestion on the failing L4: %+v", matches)
			}
			target.InstanceType = "g5.xlarge"
			if len(inferencefix.Matches(target, nil, fixes)) != 0 {
				t.Fatal("Gemma hardware recommendation escaped the failing target")
			}
		default:
			if len(matches) != 0 {
				t.Fatalf("unexpected fixes on %s: %+v", row.ID, matches)
			}
		}
	}
	if !seen["general-g6"] || !seen["general-g5"] || !seen["gemma"] {
		t.Fatal("missing qualification cases")
	}
}

func TestWorkloadImageMatchesCampaignExpectations(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join(workloadCampaignDir, "vllm-*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("discover vLLM campaigns: %v (found %d)", err, len(paths))
	}
	for _, path := range paths {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			checkWorkloadCampaignImages(t, name)
		})
	}
}

func qualificationImageFixture(spec workloadMatrixSpec) plan.Image {
	row, campaign := spec.Row, spec.Campaign

	pipeline := ""
	if row.TextOnly {
		pipeline = "image-text-to-text"
	}
	if row.ReasoningParser == "gemma4" {
		pipeline = "any-to-any"
	}
	hf := &common.ModelSourceHuggingFace{RepoID: row.Model, Revision: row.Revision, PipelineTag: pipeline, SafetensorsParametersByDtype: map[string]int64{row.CheckpointDType: 1}, Config: &common.HFModelConfig{Architectures: []string{row.Architecture}, ModelType: row.ModelType, TextModelType: row.TextModelType, MaxModelLen: 262144}}
	inference := plan.ImageInference{RuntimeArgs: workloadRuntimeArgs(row.MaxModelLen, row.MaxNumSeqs)}
	return plan.Image{Component: plan.Component{OnDeploy: common.ActionCreate}, InstanceType: row.InstanceType, Inference: inference, Resolved: &plan.ImageResolution{Architecture: "x86_64", Accelerator: "nvidia", Fingerprint: "pinned", GPU: &plan.ImageGPU{Count: 1, InstanceType: row.InstanceType}, Inference: inference, TextOnly: row.TextOnly, ReasoningParser: row.ReasoningParser, Runtime: plan.ImageRuntimeSnapshot{Type: plan.RuntimeTypeVLLM, Tag: campaign.RuntimeVersion, Digest: campaign.RuntimeDigest}, Model: plan.ImageModelSnapshot{Source: common.ModelSource{Type: common.ModelSourceTypeHuggingFace, HuggingFace: hf}}}}
}

func checkWorkloadCampaignImages(t *testing.T, name string) {
	campaign, _, _, err := loadWorkloadCampaign(name)
	if err != nil {
		t.Fatal(err)
	}
	if name != "vllm-"+strings.TrimPrefix(campaign.RuntimeVersion, "v")+".json" {
		t.Fatal("filename differs from pinned runtime version")
	}
	for _, row := range campaign.Rows {
		t.Run(row.ID, func(t *testing.T) {
			spec := workloadMatrixSpec{
				Row: row, ApprovedRow: &row, Campaign: campaign, Revision: row.Revision,
				RuntimeDigest: campaign.RuntimeDigest, MaxModelLen: row.MaxModelLen,
				// The internal regression takes its vCPU ceiling from the operator.
				MaxGVTvCPUs: max(1, row.MaxGVTvCPUs), MaxGPUInstances: row.MaxGPUInstances,
				SpendCeilingUSD: 50, Deadline: 4 * time.Hour, CleanupTimeout: time.Hour,
			}
			newImage := func() plan.Image { return qualificationImageFixture(spec) }
			if err := validateWorkloadImage(spec, newImage()); err != nil {
				t.Fatal(err)
			}
			checkCampaignLaunch(t, newImage(), row)
			changes := map[string]func(*plan.Image){
				"repository": func(i *plan.Image) { i.Resolved.Model.Source.HuggingFace.RepoID = "other/model" },
				"revision":   func(i *plan.Image) { i.Resolved.Model.Source.HuggingFace.Revision = strings.Repeat("c", 40) },
				"runtime":    func(i *plan.Image) { i.Resolved.Runtime.Tag = "v0.33.0" },
				"architecture": func(i *plan.Image) {
					i.Resolved.Model.Source.HuggingFace.Config.Architectures = []string{"DifferentArchitecture"}
				},
				"model type": func(i *plan.Image) { i.Resolved.Model.Source.HuggingFace.Config.ModelType = "other" },
				"text only":  func(i *plan.Image) { i.Resolved.TextOnly = !row.TextOnly },
				"reasoning":  func(i *plan.Image) { i.Resolved.ReasoningParser = "wrong" },
				"scheduler":  func(i *plan.Image) { i.Resolved.Inference.RuntimeArgs = nil },
				"unapproved scheduler": func(i *plan.Image) {
					i.Inference.RuntimeArgs["max-num-seqs"] = "99"
					i.Resolved.Inference = i.Inference

				},
				"gpu memory": func(i *plan.Image) {
					i.Inference.RuntimeArgs["gpu-memory-utilization"] = "0.95"
					i.Resolved.Inference = i.Inference
				},
				"context": func(i *plan.Image) { i.Inference.RuntimeArgs["max-model-len"] = "8193" },
			}
			if row.Architecture == "" {
				delete(changes, "architecture")
			}
			if row.ModelType == "" {
				delete(changes, "model type")
			}
			if row.CheckpointDType != "" {
				changes["checkpoint dtype"] = func(i *plan.Image) {
					delete(i.Resolved.Model.Source.HuggingFace.SafetensorsParametersByDtype, row.CheckpointDType)
				}
			}
			for name, change := range changes {
				t.Run(name, func(t *testing.T) {
					image := newImage()
					change(&image)
					if validateWorkloadImage(spec, image) == nil {
						t.Fatal("invalid image accepted")
					}
				})
			}
		})
	}
}

// Check the command that the image worker would run for every pinned campaign row.
func checkCampaignLaunch(t *testing.T, img plan.Image, row workloadMatrixRow) {
	t.Helper()
	img.ModelID = "mdl-test1234"
	img.Resolved.Runtime.UpstreamImageRef = "docker.io/vllm/vllm-openai"
	dest, err := imagebuild.BuildImageAMIDestination(imagebuild.ImageBuildDestinationParams{
		ProjectID: "prj-test1234", Image: img, Region: "us-east-1",
		RegistryURI:   "123456789012.dkr.ecr.us-east-1.amazonaws.com",
		HasStateModel: true, StateModel: state.Model{Status: state.ModelStatusReady},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/opt/lvx/model", "--max-model-len=" + strconv.Itoa(row.MaxModelLen)}
	if row.MaxNumSeqs > 0 {
		want = append(want, "--max-num-seqs="+strconv.Itoa(row.MaxNumSeqs))
	}
	if row.TextOnly {
		want = append(want, "--language-model-only", "--disable-mm-embeds")
	}
	if row.ReasoningParser != "" {
		want = append(want, "--reasoning-parser", row.ReasoningParser)
	}
	if !reflect.DeepEqual(dest.ContainerStartCommand, want) || !strings.HasSuffix(dest.CachedImageURI, "@"+img.Resolved.Runtime.Digest) {
		t.Fatalf("campaign launch %q at %q, want %q pinned to %s", dest.ContainerStartCommand, dest.CachedImageURI, want, img.Resolved.Runtime.Digest)
	}
}

func TestAWSFailureClassificationDoesNotExposeStderr(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"secret-value AccessDenied private-path", "AWS access denied"},
		{"secret-value ExpiredToken", "expired AWS credentials"},
		{"secret-value NoSuchKey", "S3 object missing"},
		{"secret-value unrelated error", ""},
	} {
		got := classifyLiveAWSError([]byte(tc.input))
		if got != tc.want || strings.Contains(got, "secret-value") {
			t.Fatalf("classification=%q want=%q", got, tc.want)
		}
	}
}

func TestRegressionGraphRequiresOneAuthenticatedFixedCapacityService(t *testing.T) {
	service := plan.Service{Component: plan.Component{ID: "srv-test1234"}, ImageID: "img-test1234", InstanceType: "g4dn.xlarge", GPU: &plan.ImageGPU{InstanceType: "g4dn.xlarge", Count: 1}, Scaling: plan.ServiceScaling{MinInstances: 1, MaxInstances: 1}}
	endpoint := plan.Endpoint{Component: plan.Component{ID: "ept-test1234"}, ServiceID: service.ID, PathPrefix: "/"}
	key := plan.Key{Component: plan.Component{ID: "key-test1234"}, EndpointID: endpoint.ID, RateLimitPerMin: 60}
	project := plan.Project{Images: []plan.Image{{Component: plan.Component{ID: "img-test1234"}}}, Services: []plan.Service{service}, Endpoints: []plan.Endpoint{endpoint}, Keys: []plan.Key{key}}
	if _, err := validateRegressionServiceGraph("img-test1234", "g4dn.xlarge", project); err != nil {
		t.Fatal(err)
	}
	if _, err := validateWorkloadServiceGraph("img-test1234", "g4dn.xlarge", 600, project); err == nil {
		t.Fatal("benchmark graph must use the reviewed key rate")
	}
	project.Keys[0].RateLimitPerMin = 600
	if _, err := validateWorkloadServiceGraph("img-test1234", "g4dn.xlarge", 600, project); err != nil {
		t.Fatal(err)
	}
	project.Keys[0].RateLimitPerMin = 60
	unauthenticated := false
	project.Endpoints[0].RequireAuth = &unauthenticated
	if _, err := validateRegressionServiceGraph("img-test1234", "g4dn.xlarge", project); err == nil {
		t.Fatal("public endpoint must not pass")
	}
	project.Endpoints[0].RequireAuth = nil
	project.Services[0].Scaling.MaxInstances = 2
	if _, err := validateRegressionServiceGraph("img-test1234", "g4dn.xlarge", project); err == nil {
		t.Fatal("unreviewed fleet size must not pass")
	}
}

func TestAppliedGVTQuotaFailsClosed(t *testing.T) {
	scope := liveInventoryScope{ProjectID: "prj-test1234", Region: "us-west-2", Profile: "qualification-test"}
	for _, tc := range []struct {
		value string
		fail  bool
	}{{"8", false}, {"4", true}, {"null", true}, {"invalid", true}} {
		runner := livePreflightProcessFunc(func(context.Context, string, ...string) ([]byte, error) { return []byte(tc.value), nil })
		if err := requireAppliedGVTQuota(context.Background(), runner, scope, 8); (err != nil) != tc.fail {
			t.Fatalf("value=%s err=%v", tc.value, err)
		}
	}
}

func TestWorkloadZoneOfferingsChecksSelectedZones(t *testing.T) {
	for _, tc := range []struct {
		offerings string
		fail      bool
	}{{`["us-west-2a","us-west-2b","us-west-2c"]`, false}, {`["us-west-2a"]`, true}, {`null`, true}} {
		runner := livePreflightProcessFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if len(args) > 1 && args[1] == "describe-availability-zones" {
				return []byte(`["us-west-2a","us-west-2b","us-west-2c"]`), nil
			}
			return []byte(tc.offerings), nil
		})
		if err := checkQualificationZones(context.Background(), runner, "qualification-test", "us-west-2", 3, nil, []string{"g4dn.xlarge"}); (err != nil) != tc.fail {
			t.Fatalf("offerings=%s err=%v", tc.offerings, err)
		}
	}
}

func TestWorkloadSequenceCleansAfterFailureAndContinuesIndependentChecks(t *testing.T) {
	var calls []string
	step := func(name string, fail bool) workloadStep {
		return workloadStep{Name: name, Run: func(context.Context) error {
			calls = append(calls, name)
			if fail {
				return errors.New("failed")
			}
			return nil
		}}
	}
	results, err := executeWorkloadSteps(context.Background(), []workloadStep{step("image", false), step("service", false)}, []workloadStep{step("api", true), step("usage", false)}, step("cleanup", false), time.Second)
	if err == nil || !reflect.DeepEqual(calls, []string{"image", "service", "api", "usage", "cleanup"}) || results[2].Status != "FAIL" || results[3].Status != "PASS" {
		t.Fatalf("calls=%v results=%v err=%v", calls, results, err)
	}
	calls = nil
	_, err = executeWorkloadSteps(context.Background(), []workloadStep{step("image", true), step("service", false)}, []workloadStep{step("api", false)}, step("cleanup", false), time.Second)
	if err == nil || !reflect.DeepEqual(calls, []string{"image", "cleanup"}) {
		t.Fatalf("calls=%v err=%v", calls, err)
	}
}

func TestWorkloadCleanupGetsIndependentContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cleanup := false
	_, err := executeWorkloadSteps(ctx, nil, []workloadStep{{Name: "api", Run: func(context.Context) error { t.Fatal("cancelled check ran"); return nil }}}, workloadStep{Name: "cleanup", Run: func(ctx context.Context) error { cleanup = ctx.Err() == nil; return nil }}, time.Second)
	if err == nil || !cleanup {
		t.Fatalf("cleanup=%t err=%v", cleanup, err)
	}
}

func TestWorkloadUnsafeFailureSkipsRemainingChecks(t *testing.T) {
	var calls []string
	steps := []workloadStep{
		{Name: "disruptive", AbortOnFailure: true, Run: func(context.Context) error { calls = append(calls, "disruptive"); return errors.New("failed") }},
		{Name: "later", Run: func(context.Context) error { calls = append(calls, "later"); return nil }},
	}
	results, err := executeWorkloadSteps(context.Background(), nil, steps, workloadStep{Name: "cleanup", Run: func(context.Context) error { calls = append(calls, "cleanup"); return nil }}, time.Second)
	if err == nil || !reflect.DeepEqual(calls, []string{"disruptive", "cleanup"}) || results[1].Status != "NOT RUN" {
		t.Fatalf("calls=%v results=%v err=%v", calls, results, err)
	}
}

func TestWorkloadCleanupRejectsDifferentProjectBeforeExecutingCommands(t *testing.T) {
	_, projectDir := writeLivePreflightFixture(t, 0)
	repo := repository.NewWithPaths(filepath.Join(projectDir, defaults.PlanFileName), filepath.Join(projectDir, defaults.StateFileName))
	h := &TestHelper{t: t, tempDir: projectDir, binPath: "/does-not-exist"}
	action := modelDiversityCleanupAction(h, repo)
	err := action(context.Background(), liveCleanupTarget{ProjectID: "prj-other123", Kind: common.ComponentKindProject, ComponentID: "prj-other123"})
	if err == nil || !strings.Contains(err.Error(), "identity") {
		t.Fatalf("expected project identity rejection before executing CLI, got %v", err)
	}
}

func TestWorkloadImageRejectsFalseDetachWithoutLeakingOutput(t *testing.T) {
	_, projectDir := writeLivePreflightFixture(t, 0)
	evidence := t.TempDir()
	if err := os.Chmod(evidence, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvE2EAWSWorkloadEvidence, evidence)
	t.Setenv("DOCKER_HUB_TOKEN", "test-private-registry-token")
	path := filepath.Join(t.TempDir(), "candidate")
	if err := os.WriteFile(path, []byte(workloadImageDetachFixture), 0o700); err != nil {
		t.Fatal(err)
	}
	h := &TestHelper{t: t, tempDir: projectDir, binPath: path}
	repo := repository.NewWithPaths(filepath.Join(projectDir, defaults.PlanFileName), filepath.Join(projectDir, defaults.StateFileName))
	_, err := runWorkloadImageBuild(context.Background(), h, repo, plan.Image{Component: plan.Component{ID: "img-test1234", Name: "fixture"}}, true)
	if err == nil || strings.Contains(err.Error(), "private-cli-output") {
		t.Fatalf("expected sanitized detach failure, got %v", err)
	}
	data, err := os.ReadFile(filepath.Join(evidence, "image-detach-output.txt"))
	if err != nil || strings.Contains(string(data), "test-private-registry-token") || !strings.Contains(string(data), "[redacted]") {
		t.Fatal("private image diagnostic must scrub registry tokens")
	}
	info, err := os.Stat(filepath.Join(evidence, "image-detach-output.txt"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("image diagnostic must be owner-only")
	}
}

func TestWorkloadWorkerTerminationRequiresTerminalState(t *testing.T) {
	calls := 0
	runner := livePreflightProcessFunc(func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls++
		if name != "aws" || !strings.Contains(strings.Join(args, " "), "i-0123456789abcdef0") {
			t.Fatalf("unexpected inventory query")
		}
		if calls == 1 {
			return []byte(`["shutting-down"]`), nil
		}
		return []byte(`["terminated"]`), nil
	})
	scope := liveInventoryScope{Profile: "qualification-test", Region: "us-west-2"}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := waitForWorkloadWorkerTermination(ctx, runner, scope, "i-0123456789abcdef0", time.Nanosecond); err != nil || calls != 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	if err := waitForWorkloadWorkerTermination(ctx, runner, scope, "invalid", time.Nanosecond); err == nil || calls != 2 {
		t.Fatal("invalid instance ID must fail before querying AWS")
	}
}

func TestWorkloadRateLimitFailsSafelyWhenDeployFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "candidate")
	if err := os.WriteFile(path, []byte(workloadRateLimitFixture), 0o700); err != nil {
		t.Fatal(err)
	}
	h := &TestHelper{t: t, tempDir: dir, binPath: path}
	err := runWorkloadRateLimit(context.Background(), h, nil, concurrentServiceIdentity{KeyID: "key-test1234"}, "private-token", 60, time.Second)
	if err == nil || strings.Contains(err.Error(), "private-output") || strings.Contains(err.Error(), "private-token") {
		t.Fatalf("unsafe or missing failure: %v", err)
	}
}

func TestWorkloadKeyRotationStopsOnFailedPlanWithoutLeaking(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "candidate")
	if err := os.WriteFile(path, []byte(workloadKeyRotationFixture), 0o700); err != nil {
		t.Fatal(err)
	}
	h := &TestHelper{t: t, tempDir: dir, binPath: path}
	_, err := runWorkloadKeyRotation(context.Background(), h, nil, nil, liveInventoryScope{}, concurrentServiceIdentity{KeyID: "key-test1234"}, "private-token")
	if err == nil || strings.Contains(err.Error(), "private-output") || strings.Contains(err.Error(), "private-token") {
		t.Fatalf("unsafe or missing failure: %v", err)
	}
}

func TestWorkloadCapacityChecksActualASGState(t *testing.T) {
	calls := 0
	runner := livePreflightProcessFunc(func(context.Context, string, ...string) ([]byte, error) {
		calls++
		if calls == 1 {
			return []byte(`{"AutoScalingGroups":[{"MinSize":0,"MaxSize":0,"DesiredCapacity":0,"Instances":[{"LifecycleState":"Terminating","HealthStatus":"Healthy"}]}]}`), nil
		}
		return []byte(`{"AutoScalingGroups":[{"MinSize":0,"MaxSize":0,"DesiredCapacity":0,"Instances":[]}]}`), nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := waitWorkloadCapacity(ctx, runner, liveInventoryScope{Region: "us-west-2", Profile: "qualification-test"}, "asg-test1234", 0, time.Nanosecond); err != nil || calls != 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	incomplete := livePreflightProcessFunc(func(context.Context, string, ...string) ([]byte, error) {
		return []byte(`{"AutoScalingGroups":[{"Instances":[]}]}`), nil
	})
	if err := waitWorkloadCapacity(ctx, incomplete, liveInventoryScope{Region: "us-west-2", Profile: "qualification-test"}, "asg-test1234", 0, time.Nanosecond); err == nil {
		t.Fatal("missing capacity fields must not be accepted as zero")
	}
}

func TestWorkloadCleanupStillTearsDownWhenBaselineAuditFails(t *testing.T) {
	_, projectDir := writeLivePreflightFixture(t, 0)
	repo := repository.NewWithPaths(filepath.Join(projectDir, defaults.PlanFileName), filepath.Join(projectDir, defaults.StateFileName))
	project, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	trace := filepath.Join(dir, "trace")
	t.Setenv("WORKLOAD_TEST_TRACE", trace)
	path := filepath.Join(dir, "candidate")
	script := workloadCleanupAuditFailureFixture
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	h := &TestHelper{t: t, tempDir: projectDir, binPath: path}
	err = cleanupWorkloadProject(context.Background(), h, repo, nil, liveInventoryScope{ProjectID: project.ID, Region: "us-west-2", Profile: "qualification-test"}, "123456789012", concurrentImageIdentity{}, concurrentServiceIdentity{})
	output, readErr := os.ReadFile(trace)
	if readErr != nil || err == nil || !strings.Contains(string(output), "project delete --cascade --yes") || !strings.Contains(string(output), "deploy --yes --keep-local-files --wait-services") {
		t.Fatalf("cleanup did not proceed after audit failure: %s, %v, %v", output, err, readErr)
	}
}

func TestWorkloadCleanupUsesScopedDiscoveryAfterEarlyFailure(t *testing.T) {
	_, projectDir := writeLivePreflightFixture(t, 0)
	repo := repository.NewWithPaths(filepath.Join(projectDir, defaults.PlanFileName), filepath.Join(projectDir, defaults.StateFileName))
	project, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "candidate")
	script := workloadCleanupScopedDiscoveryFixture
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	h := &TestHelper{t: t, tempDir: projectDir, binPath: path}
	err = cleanupWorkloadProject(context.Background(), h, repo, nil, liveInventoryScope{ProjectID: project.ID, Region: "us-west-2", Profile: "qualification-test"}, "123456789012", concurrentImageIdentity{}, concurrentServiceIdentity{})
	if err != nil {
		t.Fatal(err)
	}
}
