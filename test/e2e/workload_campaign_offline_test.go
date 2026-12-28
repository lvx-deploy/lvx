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
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/ec2quota"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

func campaignEnv(t *testing.T) map[string]string {
	t.Helper()
	const file = "vllm-0.36.0.json"
	_, _, hash, err := loadWorkloadCampaign(file)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	return map[string]string{
		envBuildConcurrency: "2", envCampaignCommit: strings.Repeat("a", 40), envCampaignHash: hash, envCampaignRows: "general-g5,general-g6",
		EnvE2EAWSWorkloadManifest: file, EnvE2EAWSMaxGPUInstances: "2", EnvE2EAWSMaxGVTvCPUs: "16",
		EnvE2EAWSWorkloadCeiling: "50", EnvE2EAWSWorkloadHourly: "300", EnvE2EAWSWorkloadFixed: "600", EnvE2EAWSWorkloadReserve: "1000",
		EnvE2EAWSWorkloadApprovedMinutes: "421", EnvE2EAWSWorkloadStarted: now.Add(-time.Minute).Format(time.RFC3339), EnvE2EAWSWorkloadDeadline: now.Add(7 * time.Hour).Format(time.RFC3339), EnvE2EAWSWorkloadCleanupMinutes: "90",
	}
}

func TestSharedCampaignSelection(t *testing.T) {
	env := campaignEnv(t)
	specs, budget, err := loadSharedRows(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 2 || specs[0].MaxGVTvCPUs != 8 || specs[1].MaxGVTvCPUs != 16 || specs[0].Revision != specs[1].Revision || budget.CeilingCents != 5000 {
		t.Fatal("row bounds or campaign pins changed")
	}
	for i, s := range specs {
		args := strings.Join(campaignImageArgs(s), " ")
		for _, token := range []string{"Qwen/Qwen3.5-9B:" + s.Revision, "--runtime vllm@v0.36.0", "--instance-type " + []string{"g5.xlarge", "g6.2xlarge"}[i], "--runtime-arg max-num-seqs=128", "--runtime-arg max-model-len=8192"} {
			if !strings.Contains(args, token) {
				t.Fatalf("missing %q in %q", token, args)
			}
		}
	}
	for _, bad := range []struct{ key, value string }{
		{envCampaignRows, ""}, {envCampaignRows, "general-g5,general-g5"}, {envCampaignRows, "regression,general-g6"}, {envCampaignRows, "llama"}, {envCampaignRows, "unknown"}, {envCampaignRows, "general-g6,../bad"},
		{EnvE2EAWSWorkloadManifest, ""}, {envCampaignHash, strings.Repeat("b", 64)}, {envCampaignCommit, "HEAD"}, {EnvE2EAWSWorkloadRow, "general-g5"}, {EnvE2EAWSRunWorkloadMatrix, "1"},
		{EnvE2EAWSWorkloadCeiling, "none"}, {EnvE2EAWSWorkloadCeiling, "20"}, {EnvE2EAWSMaxGVTvCPUs, "8"}, {EnvE2EAWSMaxGPUInstances, "1"}, {EnvE2EAWSWorkloadDigest, "sha256:" + strings.Repeat("b", 64)},
	} {
		m := maps.Clone(env)
		m[bad.key] = bad.value
		if _, _, err := loadSharedRows(func(k string) string { return m[k] }); err == nil {
			t.Errorf("accepted %s=%q", bad.key, bad.value)
		}
	}
}

func TestSharedCampaignLifecycle(t *testing.T) {
	env := campaignEnv(t)
	specs, b, err := loadSharedRows(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode, setup, first, second, final string
		calls                             int
	}{
		{"pass", "PASS", "PASS", "PASS", "PASS", 2},
		{"setup", "BLOCKED", "NOT RUN", "NOT RUN", "PASS", 0},
		{"local", "PASS", "FAIL", "PASS", "PASS", 2},
		{"unsafe", "PASS", "FAIL", "NOT RUN", "PASS", 1},
		{"reset", "PASS", "BLOCKED", "NOT RUN", "PASS", 1},
		{"expired", "BLOCKED", "NOT RUN", "NOT RUN", "PASS", 0},
		{"cancel", "PASS", "PASS", "NOT RUN", "PASS", 1},
		{"teardown", "PASS", "PASS", "PASS", "FAIL", 2},
		{"build", "PASS", "NOT RUN", "NOT RUN", "PASS", 0},
		{"evidence", "PASS", "NOT RUN", "NOT RUN", "PASS", 0},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			setup, rows, cleanup := 0, 0, 0
			var last campaignResult
			budget := b
			if tc.mode == "expired" {
				budget.Started = time.Now().Add(-2 * time.Hour)
				budget.WorkDeadline = time.Now().Add(-time.Minute)
			}
			fail := errors.New("fixture")
			err := executeCampaign(ctx, env[envCampaignCommit], specs, budget, campaignActions{
				setup: func(context.Context) error {
					setup++
					if tc.mode == "setup" {
						return fail
					}
					return nil
				},
				build: func(ctx context.Context, batch []workloadMatrixSpec, measure measureBuildPhase) error {
					return measure("image builds", []string{batch[0].Row.ID, batch[1].Row.ID}, func() error {
						if tc.mode == "pass" {
							time.Sleep(2 * time.Millisecond)
						}
						if tc.mode == "build" {
							return fail
						}
						return nil
					})
				},
				row: func(ctx context.Context, s workloadMatrixSpec) (string, error) {
					if deadline, _ := ctx.Deadline(); !deadline.Equal(budget.WorkDeadline) {
						t.Fatal("budget reset")
					}
					if s.Row.ID != specs[rows].Row.ID {
						t.Fatal("order changed")
					}
					rows++
					if rows == 1 {
						switch tc.mode {
						case "local":
							return "FAIL", nil
						case "unsafe":
							return "FAIL", fail
						case "reset":
							return "BLOCKED", fail
						case "cancel":
							cancel()
						}
					}
					return "PASS", nil
				},
				teardown: func(ctx context.Context) error {
					cleanup++
					deadline, ok := ctx.Deadline()
					if ctx.Err() != nil || !ok || time.Until(deadline) > specs[0].CleanupTimeout {
						t.Fatal("invalid teardown reserve")
					}
					if tc.mode == "teardown" {
						return fail
					}
					return nil
				},
				save: func(r campaignResult) error {
					last = r
					if tc.mode == "evidence" && r.Teardown == "NOT RUN" && r.Setup == "PASS" {
						return fail
					}
					return nil
				},
			})
			if tc.mode == "pass" && (last.Builds != "PASS" || len(last.Phases) != 1 || last.Phases[0].ElapsedMS < 1 || !slices.Equal(last.Phases[0].Rows, []string{"general-g5", "general-g6"})) {
				t.Fatal("missing batch timing or identity")
			}
			if tc.mode == "build" && (last.Builds != "FAIL" || len(last.Phases) != 1 || last.Phases[0].Status != "FAIL") {
				t.Fatal("build failure lost")
			}
			if (err == nil) != (tc.mode == "pass") || cleanup != 1 || setup > 1 || rows != tc.calls || last.Setup != tc.setup || last.Teardown != tc.final || last.Rows[0].Status != tc.first || last.Rows[1].Status != tc.second {
				t.Fatalf("setup=%d rows=%d cleanup=%d last=%+v err=%v", setup, rows, cleanup, last, err)
			}
		})
	}
}

func TestCampaignIsolationAndEvidence(t *testing.T) {
	reset := workloadResult{Name: "row cleanup and shared project verification", Status: "PASS"}
	for _, name := range []string{"reasoning API", "context boundary", "usage and privacy schema", "two-instance overlap", "regional workload measurement", "image build and resume"} {
		s, err := campaignRowOutcome([]workloadResult{{Name: name, Status: "FAIL"}, reset}, errors.New("failed"))
		if s != "FAIL" || (err == nil) != (name == "reasoning API" || name == "context boundary") {
			t.Fatalf("incorrect disposition %s: %s %v", name, s, err)
		}
	}
	reset.Status = "FAIL"
	if s, err := campaignRowOutcome([]workloadResult{{Name: "reasoning API", Status: "FAIL"}, reset}, nil); err == nil || s != "BLOCKED" {
		t.Fatal("continued after reset failure")
	}
	dir := t.TempDir()
	if err := (campaignResult{Setup: "PASS"}).save(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "campaign.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("checkpoint is not private")
	}
	var steps []workloadStep
	for _, name := range []string{"initial CUDA startup", "reasoning API", "text-only media rejection and no fetch", "usage and privacy schema", "regional workload measurement", "two-instance overlap", "key rate limit and restoration", "key rotation", "scale to zero and restore", "replacement operational privacy and execution dtype"} {
		steps = append(steps, workloadStep{Name: name})
	}
	got := compatibilityChecks(slices.Clone(steps))
	if len(got) != 6 {
		t.Fatal("wrong compatibility coverage")
	}
	for i := range got {
		if got[i].AbortOnFailure != (got[i].Name != "reasoning API" && got[i].Name != "context boundary") {
			t.Fatalf("incorrect failure handling for %s", got[i].Name)
		}
		if got[i].Name != steps[i].Name {
			t.Fatal("required compatibility check lost")
		}
	}
}

func TestSharedBaselineRequiresHealthyPinnedResources(t *testing.T) {
	p := plan.Project{}
	p.Credentials.DockerHub.Username = "test"
	s := state.Project{Provider: state.ProjectProvider{AWS: &state.ProviderAWS{AutomationRoleARN: "role"}}}
	if err := validateCampaignStart(p, s); err != nil {
		t.Fatal(err)
	}
	p.Network.Foundation.Cidr = "10.0.0.0/16"
	p.Network.Foundation.ZoneCount = 2
	p.Network.Edge.Enabled = true
	p.Network.Edge.Egress.NAT.Mode = "single"
	if validateCampaignStart(p, s) == nil {
		t.Fatal("accepted existing edge")
	}
	s.Network = state.Network{Status: state.NetworkStatusReady, AWS: &state.NetworkAWS{Foundation: state.NetworkAWSFoundation{VPC: state.NetworkVPC{ID: "vpc"}, Subnets: []state.NetworkSubnet{{ID: "subnet"}}}, Edge: state.NetworkAWSEdge{LoadBalancer: &state.NetworkLoadBalancer{ARN: "lb"}}}}
	b, err := inspectCampaignBaseline(p, s, nil, campaignBaseline{})
	if err != nil {
		t.Fatal(err)
	}
	src := common.ModelSource{Type: common.ModelSourceTypeHuggingFace, HuggingFace: &common.ModelSourceHuggingFace{RepoID: "test/model", Revision: "pin"}}
	p.Models = []plan.Model{{Component: plan.Component{ID: "mdl-test1234"}, Resolved: &plan.ModelResolution{Source: src}}}
	s.Models = []state.Model{{Component: state.Component{ID: "mdl-test1234"}, Source: src, Status: state.ModelStatusReady}}
	s.Provider.AWS.Storage.BucketName = "bucket"
	approved := map[string]string{"test/model:pin": "mdl-test1234"}
	b, err = inspectCampaignBaseline(p, s, approved, b)
	if err != nil {
		t.Fatal(err)
	}
	reject := func(reason string) {
		t.Helper()
		if _, err := inspectCampaignBaseline(p, s, approved, b); err == nil {
			t.Fatal("accepted " + reason)
		}
	}
	s.Services = []state.Service{{}}
	reject("service")
	s.Services = nil
	p.Keys = []plan.Key{{}}
	reject("key")
	p.Keys = nil
	s.Network.AWS.Edge.LoadBalancer.ARN = "other"
	reject("new ALB")
	s.Network.AWS.Edge.LoadBalancer.ARN = "lb"
	s.Provider.AWS.Storage.BucketName = "other"
	reject("bucket drift")
	s.Provider.AWS.Storage.BucketName = "bucket"
	s.Models[0].Status = state.ModelStatus("FAILED")
	reject("failed model")
	s.Models[0].Status = state.ModelStatusReady
	s.Models[0].Source.HuggingFace.Revision = "other"
	reject("model drift")
}

type campaignInventoryRunner struct{ leak string }

func (f campaignInventoryRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name != "aws" || len(args) < 2 {
		return nil, fmt.Errorf("unexpected call")
	}
	if args[1] == f.leak {
		return []byte(`["residual"]`), nil
	}
	switch args[1] {
	case "describe-auto-scaling-groups":
		return []byte(`{"AutoScalingGroups":[]}`), nil
	case "describe-target-groups":
		return []byte(`{"TargetGroups":[]}`), nil
	case "describe-nat-gateways":
		return []byte(`{"NatGateways":[]}`), nil
	case "describe-instances":
		return []byte(`{"Reservations":[]}`), nil
	case "get-resources":
		return []byte(`{"ResourceTagMappingList":[]}`), nil
	case "describe-images", "describe-snapshots":
		if !slices.Contains(args, "--query") {
			return []byte(`{"Images":[],"Snapshots":[]}`), nil
		}
	}
	return []byte("[]"), nil
}

func TestSharedRowDirectInventory(t *testing.T) {
	c := sharedWorkloadProject{scope: liveInventoryScope{ProjectID: "prj-test1234", Region: "us-east-1", Profile: "test"}}
	img := concurrentImageIdentity{SnapshotIDs: []string{"snap-0123456789abcdef0"}, AMI: "ami-0123456789abcdef0"}
	srv := concurrentServiceIdentity{ASGName: "lvx-prj-test1234-srv-test1234", ServiceID: "srv-test1234", KeyID: "key-test1234", KeySecretARN: "secret", TargetGroupARN: "target"}
	for _, leak := range []string{"", "describe-volumes", "describe-launch-templates", "describe-instances", "describe-snapshots", "describe-images", "get-resources"} {
		c.runner = campaignInventoryRunner{leak}
		ok, err := c.rowAbsent(t.Context(), img, srv)
		if ok != (leak == "") {
			t.Fatalf("leak=%q absent=%t err=%v", leak, ok, err)
		}
	}
}

// Run real CLI planning twice against a local model registry. Only AWS
// settlement is simulated. The second build must reuse the first model ID.
func TestSharedCampaignG5G6Planning(t *testing.T) {
	cfg := campaignEnv(t)
	specs, _, err := loadSharedRows(func(k string) string { return cfg[k] })
	if err != nil {
		t.Fatal(err)
	}
	hf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/config.json") {
			fmt.Fprint(w, `{"architectures":["Qwen3_5ForConditionalGeneration"],"model_type":"qwen3_5","text_config":{"model_type":"qwen3_5_text","max_position_embeddings":262144}}`)
			return
		}
		fmt.Fprintf(w, `{"sha":%q,"pipeline_tag":"image-text-to-text","safetensors":{"parameters":{"BF16":9000000000},"total":9000000000}}`, specs[0].Revision)
	}))
	defer hf.Close()
	env := []string{defaults.HFRevisionAPIBaseEnv + "=" + hf.URL, defaults.E2EStubRegistryEnv + "=1", defaults.E2EStubEC2OfferingsEnv + "=1"}
	h := NewTestHelper(t)
	h.InitProject("campaign-test", "us-east-1").AssertSuccess(t)
	h.RunWithEnv(env, "network", "edge", "add", "--nat-mode", "single").AssertSuccess(t)
	repo := repository.NewWithPaths(filepath.Join(h.tempDir, defaults.PlanFileName), filepath.Join(h.tempDir, defaults.StateFileName))
	h.RunWithEnv(env, "model", "add", campaignPin(specs[0]), "--name", "qual-general-g5", "--yes").AssertSuccess(t)
	p, err := repo.ReadPlan()
	if err != nil || len(p.Models) != 1 || p.Models[0].Resolved == nil || p.Models[0].OnDeploy != common.ActionCreate {
		t.Fatal("expected one pending CPU staging task")
	}
	model := p.Models[0]
	p.Network.Foundation.OnDeploy = ""
	p.Network.Edge.OnDeploy = ""
	p.Models[0].OnDeploy = ""
	if err := repo.WritePlan(p); err != nil {
		t.Fatal(err)
	}
	settled := state.Project{ID: p.ID, Name: p.Name, Provider: state.ProjectProvider{AWS: &state.ProviderAWS{Region: "us-east-1"}}, Network: state.Network{Status: state.NetworkStatusReady}, Models: []state.Model{{Component: state.Component{ID: model.ID}, Source: model.Resolved.Source, Status: state.ModelStatusReady}}}
	if err := repo.WriteState(settled); err != nil {
		t.Fatal(err)
	}
	builds := map[string]string{}
	for i, spec := range specs {
		h.RunWithEnv(env, campaignImageArgs(spec)...).AssertSuccess(t)
		p, err = repo.ReadPlan()
		if err != nil || len(p.Images) != i+1 || !p.Network.Edge.Enabled || len(p.Models) != 1 {
			t.Fatal("expected both images to share one staged model and network")
		}
		idx := slices.IndexFunc(p.Images, func(img plan.Image) bool { return img.Name == "qual-"+spec.Row.ID })
		if idx < 0 {
			t.Fatal("campaign image missing")
		}
		img := p.Images[idx]
		if img.ModelID != model.ID || img.Resolved == nil || img.Resolved.Runtime.Tag != spec.Campaign.RuntimeVersion || img.Resolved.Model.Source.HFRevision() != spec.Revision || img.InstanceType != spec.Row.InstanceType || !maps.Equal(img.Inference.RuntimeArgs, workloadRuntimeArgs(8192, 128)) {
			t.Fatal("planned image differs from campaign")
		}
		// The local registry returns a synthetic digest. Validate the remaining
		// CLI-resolved inputs against the same gate used before a live launch.
		resolved := *img.Resolved
		resolved.Runtime.Digest = spec.RuntimeDigest
		img.Resolved = &resolved
		if err := validateWorkloadImage(spec, img); err != nil {
			t.Fatal(err)
		}
		builds[img.ID] = img.InstanceType
	}
	summary, err := summarizeApprovedGPUPlan(p, settled, "", builds)
	if err != nil || summary.ImageBuildWorkers != 2 || summary.MaximumInstances != 2 {
		t.Fatalf("mixed preflight: %+v %v", summary, err)
	}
	if _, err := summarizeLiveGPUPlan(p, settled, specs[0].Row.InstanceType); err == nil {
		t.Fatal("isolated preflight accepted mixed hardware")
	}
	builds[p.Images[0].ID] = p.Images[1].InstanceType
	if _, err := summarizeApprovedGPUPlan(p, settled, "", builds); err == nil {
		t.Fatal("accepted changed worker type")
	}
	delete(builds, p.Images[0].ID)
	if _, err := summarizeApprovedGPUPlan(p, settled, "", builds); err == nil {
		t.Fatal("accepted unapproved build")
	}
	c := sharedWorkloadProject{ready: map[string]campaignImage{}}
	for i, img := range p.Images {
		p.Images[i].OnDeploy = ""
		identity := concurrentImageIdentity{ImageID: img.ID, AMI: fmt.Sprintf("ami-%d", i), SnapshotIDs: []string{fmt.Sprintf("snap-%d", i)}}
		c.ready[img.ID] = campaignImage{img.Name, img, identity}
		si := state.Image{Component: state.Component{ID: img.ID}, Status: state.ImageStatusReady, ModelID: img.ModelID, InstanceType: img.InstanceType}
		si.Build.Destination.AMIID = identity.AMI
		si.Build.Destination.RootSnapshotIDs = identity.SnapshotIDs
		settled.Images = append(settled.Images, si)
	}
	if err := c.verifyImages(p, settled); err != nil {
		t.Fatal(err)
	}
	t.Run("restore paused builds", func(t *testing.T) {
		active := p
		// The fixture plans the edge but never runs the deploy that settles its intent.
		active.Network.Foundation.OnDeploy = ""
		active.Network.Edge.OnDeploy = ""
		active.Images = slices.Clone(p.Images)
		for i, img := range active.Images {
			resolved := *img.Resolved
			resolved.Runtime.Digest = specs[0].RuntimeDigest
			active.Images[i].Resolved = &resolved
		}
		st := settled
		st.Provider.AWS.Storage.BucketName = "bucket"
		st.Provider.AWS.AutomationRoleARN = "role"
		st.Network.AWS = &state.NetworkAWS{Foundation: state.NetworkAWSFoundation{VPC: state.NetworkVPC{ID: "vpc"}, Subnets: []state.NetworkSubnet{{ID: "subnet"}}}, Edge: state.NetworkAWSEdge{LoadBalancer: &state.NetworkLoadBalancer{ARN: "lb"}}}
		rebuilt := sharedWorkloadProject{models: map[string]string{}, ready: map[string]campaignImage{}}
		rebuilt.project.ProjectID = active.ID
		if err := rebuilt.restoreImages(active, st, specs, campaignPause{Built: 2, NAT: "nat"}); err != nil {
			t.Fatal(err)
		}
		if len(rebuilt.models) != 1 || len(rebuilt.ready) != 2 || rebuilt.baseline.nat != "nat" || rebuilt.runtimeDigest != specs[0].RuntimeDigest || rebuilt.cacheRepository == "" {
			t.Fatal("incomplete resumed project")
		}
		t.Run("only reattach to the original batch", func(t *testing.T) {
			active := active
			building := st
			building.Images = slices.Clone(st.Images)
			var watch campaignActive
			for i := range building.Images {
				img := &building.Images[i]
				img.Build = state.ImageBuild{Status: common.StagingTaskStatusRunning}
				img.Status = state.ImageStatusBuilding
				watch.Build = append(watch.Build, concurrentImageIdentity{ImageID: img.ID})
			}
			// The intentionally partial fixture network needs repair and
			// must block a watch. Isolate the two builds to test resume.
			if verifyWatchSession(active, building, &watch) == nil {
				t.Fatal("accepted pending repair")
			}
			active.Network = plan.Network{}
			building.Network = state.Network{}
			if err := verifyWatchSession(active, building, &watch); err != nil {
				t.Fatal(err)
			}
			watch.Build[0].ImageID = "img-other"
			if verifyWatchSession(active, building, &watch) == nil {
				t.Fatal("adopted a different build")
			}
		})
		if active.Images[0].OnDeploy != "" {
			t.Fatal("resume planned a new image")
		}
		for _, kind := range []string{saveNetwork, saveStage, saveReset} {
			p0, s0 := active, st
			p0.Images, s0.Images = nil, nil
			cp := campaignPause{Reason: kind, NAT: "nat"}
			if kind == saveNetwork {
				p0.Models, s0.Models = nil, nil
			}
			if kind == saveReset {
				cp.Served = len(specs)
				cp.CacheRepository = rebuilt.cacheRepository
			}
			resumed := sharedWorkloadProject{ready: map[string]campaignImage{}, models: map[string]string{}}
			if err := resumed.restoreImages(p0, s0, specs, cp); err != nil || len(resumed.models) != len(p0.Models) {
				t.Fatalf("restore %s: %v", kind, err)
			}
		}
		// The first service reset removed only G5. A resumed campaign must
		// still validate G6 against its own row, without rebuilding either.
		remaining, observed := active, st
		remaining.Images = active.Images[1:]
		observed.Images = st.Images[1:]
		suffix := sharedWorkloadProject{models: map[string]string{}, ready: map[string]campaignImage{}}
		suffix.project.ProjectID = active.ID
		cp := campaignPause{Built: 1, Served: 1, NAT: "nat", Reason: pauseResetSSO}
		if err := suffix.restoreImages(remaining, observed, specs, cp); err != nil {
			t.Fatal(err)
		}
		if len(suffix.ready) != 1 || suffix.ready[remaining.Images[0].ID].row != specs[1].Row.ID || len(suffix.models) != 1 {
			t.Fatal("did not restore only the unserved G6 image")
		}
		if suffix.restoreImages(remaining, observed, specs, campaignPause{Built: 1}) == nil {
			t.Fatal("restored a different row")
		}
		active.Images[0].Resolved.Runtime.Digest = "different"
		if rebuilt.restoreImages(active, st, specs, campaignPause{Built: 2, NAT: "nat"}) == nil {
			t.Fatal("accepted changed pin")
		}
	})
	if !c.matchArtifacts([]string{"ami-1", "ami-0"}, false) || c.matchArtifacts([]string{"ami-1"}, false) || c.matchArtifacts([]string{"snap-0", "snap-1", "extra"}, true) {
		t.Fatal("retained inventory mismatch")
	}
	delete(c.ready, p.Images[0].ID)
	p.Images = p.Images[1:]
	settled.Images = settled.Images[1:]
	if err := c.verifyImages(p, settled); err != nil || !c.matchArtifacts([]string{"snap-1"}, true) || c.matchArtifacts([]string{"ami-1", "ami-0"}, false) {
		t.Fatal("incorrect cleanup with retained sibling")
	}
	settled.Images[0].Build.Destination.AMIID = "replaced"
	if c.verifyImages(p, settled) == nil {
		t.Fatal("accepted substituted AMI")
	}
	settled.Images = nil
	if c.verifyImages(p, settled) == nil {
		t.Fatal("accepted missing sibling")
	}
}

func TestCampaignEvidenceOutsideCheckout(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "evidence")
	if err := os.Mkdir(inside, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "checkout")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{inside, filepath.Join(alias, "evidence")} {
		if validateCampaignEvidence(root, path) == nil {
			t.Fatal("accepted evidence inside source")
		}
	}
	outside := t.TempDir()
	if err := os.Chmod(outside, 0700); err != nil {
		t.Fatal(err)
	}
	if err := validateCampaignEvidence(root, outside); err != nil {
		t.Fatal(err)
	}
}

func TestCampaignFinalInventory(t *testing.T) {
	c := sharedWorkloadProject{scope: liveInventoryScope{ProjectID: "prj-test1234", Region: "us-east-1", Profile: "test"}}
	for _, leak := range []string{"", "describe-nat-gateways", "describe-instances", "describe-images", "describe-volumes", "describe-snapshots", "describe-launch-templates"} {
		c.runner = campaignInventoryRunner{leak}
		if err := c.verifyFinalInventory(t.Context()); (err == nil) != (leak == "") {
			t.Fatalf("leak=%q err=%v", leak, err)
		}
	}
}

func TestCampaignBuildHeadroom(t *testing.T) {
	env := campaignEnv(t)
	get := func(k string) string { return env[k] }
	rows, _, err := loadSharedRows(get)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"", "0", "3", "many"} {
		env[envBuildConcurrency] = v
		if _, _, err := loadSharedRows(get); err == nil {
			t.Fatalf("accepted concurrency %q", v)
		}
	}
	cost := map[string]int{"g5.xlarge": 4, "g6.2xlarge": 8}
	for _, tc := range []struct{ used, limit, want int }{{0, 2, 2}, {4, 2, 2}, {5, 2, 1}, {12, 2, 1}, {13, 2, 0}, {0, 1, 1}} {
		batch, err := nextCampaignBatch(rows, liveGVTUsage{tc.used, cost}, tc.limit, 16)
		if len(batch) != tc.want || (err == nil) != (tc.want > 0) {
			t.Fatalf("headroom %+v: %d %v", tc, len(batch), err)
		}
	}
	if !needsSharedStage(rows, nil) || needsSharedStage(rows, map[string]string{campaignPin(rows[0]): "mdl-cached"}) {
		t.Fatal("expected a single shared staging task only on cache miss")
	}
	rows[1].Revision = strings.Repeat("b", 40)
	if needsSharedStage(rows, nil) {
		t.Fatal("grouped different checkpoints")
	}
	delete(cost, "g6.2xlarge")
	if _, err := nextCampaignBatch(rows, liveGVTUsage{0, cost}, 2, 16); err == nil {
		t.Fatal("unknown vCPU demand")
	}
}

func TestCampaignMixedPreflight(t *testing.T) {
	root, dir := writeLivePreflightFixture(t, 2)
	cfg := validLiveScenarioConfig(root, dir, 2)
	repo := repository.NewWithPaths(filepath.Join(dir, defaults.PlanFileName), filepath.Join(dir, defaults.StateFileName))
	p, err := repo.ReadPlan()
	if err != nil {
		t.Fatal(err)
	}
	p.Images[1].InstanceType = "g6.2xlarge"
	p.Images[1].Resolved.GPU.InstanceType = "g6.2xlarge"
	p.Images[1].Resolved.GPU.VCPU = 8
	cfg.BuildTypes = map[string]string{}
	for i, img := range p.Images {
		p.Images[i].OnDeploy = common.ActionCreate
		cfg.BuildTypes[img.ID] = img.InstanceType
	}
	if err := repo.WritePlan(p); err != nil {
		t.Fatal(err)
	}
	offered := map[string]bool{}
	runner := livePreflightProcessFunc(func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if name == "git" {
			return nil, nil
		}
		if name != "aws" || len(args) < 2 {
			return nil, fmt.Errorf("unexpected command")
		}
		switch args[1] {
		case "describe-instance-type-offerings":
			for _, typ := range cfg.BuildTypes {
				if slices.Contains(args, "Name=instance-type,Values="+typ) {
					offered[typ] = true
					return []byte(fmt.Sprintf(`{"InstanceTypeOfferings":[{"InstanceType":%q}]}`, typ)), nil
				}
			}
		case "describe-instances":
			return []byte(`{"Reservations":[{"Instances":[{"InstanceType":"g5.xlarge"}]}]}`), nil
		case "describe-instance-types":
			if !slices.Contains(args, "g5.xlarge") || !slices.Contains(args, "g6.2xlarge") {
				t.Fatal("did not price both types")
			}
			return []byte(`{"InstanceTypes":[{"InstanceType":"g5.xlarge","VCpuInfo":{"DefaultVCpus":4}},{"InstanceType":"g6.2xlarge","VCpuInfo":{"DefaultVCpus":8}}]}`), nil
		}
		return nil, fmt.Errorf("unexpected inventory")
	})
	calls := 0
	deps := liveScenarioPreflightDeps{Process: runner, RunCandidate: func(context.Context) *CmdResult {
		calls++
		return &CmdResult{Output: "Automation Role Identity Project Account Result: READY " + ec2quota.FamilyGVT.QuotaName()}
	}}
	cfg.MaxGVTvCPUs = 15
	if _, err := runLiveScenarioPreflight(t.Context(), cfg, deps); err == nil || calls != 0 {
		t.Fatal("ignored concurrent account usage")
	}
	cfg.MaxGVTvCPUs = 16
	if _, err := runLiveScenarioPreflight(t.Context(), cfg, deps); err != nil || calls != 1 || len(offered) != 2 {
		t.Fatalf("expected both approved types: %v", err)
	}
}

func TestWorkloadAuditPrivateDiagnostics(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvE2EAWSWorkloadEvidence, dir)
	t.Setenv("DOCKER_HUB_TOKEN", "fixture-secret")
	t.Setenv(EnvE2EAWSExpectedAccountID, "123456789012")
	if err := checkWorkloadAudit("shared", &CmdResult{Output: "No orphaned resources found (42 managed resources scanned)"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		phase, reason string
		code          int
	}{
		{"shared", "orphan findings", 0}, {"pre-teardown", "command failed", 1}, {"post-teardown", "missing clean result", 0},
	} {
		output := "private-id fixture-secret 123456789012 lvx_abcdefghijklmnopqrstuv"
		if tc.phase == "shared" {
			output += " 1 orphaned resource found"
		}
		err := checkWorkloadAudit(tc.phase, &CmdResult{ExitCode: tc.code, Output: output})
		if err == nil || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "private-id") {
			t.Fatalf("unsafe or missing audit disposition: %v", err)
		}
		path := filepath.Join(dir, tc.phase+"-audit.txt")
		data, readErr := os.ReadFile(path)
		info, statErr := os.Stat(path)
		if readErr != nil || statErr != nil || info.Mode().Perm() != 0600 || !strings.Contains(string(data), "private-id") {
			t.Fatal("missing private audit diagnostic")
		}
		for _, v := range []string{"fixture-secret", "123456789012", "lvx_"} {
			if strings.Contains(string(data), v) {
				t.Fatal("unredacted diagnostic")
			}
		}
		if writeWorkloadCommandDiagnostic(tc.phase+"-audit.txt", "replacement") {
			t.Fatal("overwrote original evidence")
		}
	}
}
