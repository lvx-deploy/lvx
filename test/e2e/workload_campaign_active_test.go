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
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const (
	saveBuildWatch   = "image build watch"
	saveServiceWatch = "service startup watch"
	saveService      = "active service"
	envHoldActive    = "LVX_E2E_AWS_CAMPAIGN_HOLD_ACTIVE"
)

var (
	errActiveExpired = errors.New("AWS credentials expired while watching active qualification work")
	errActiveHeld    = errors.New("ACTIVE RECOVERY REQUIRED: GPUs, temporary access and the public route may remain active and billable. Verify immediately")
)

// Only the current invocation may publish an active point. Never persist key
// material, client IPs, prompts, generated text or arbitrary command output.
type campaignActive struct {
	Prefetch      *campaignActive `json:",omitempty"`
	Media         *mediaProgress
	Scale         *overlapProgress
	Row           string
	Started       time.Time
	Build         []concurrentImageIdentity
	ResumeChecked bool
	ServiceHash   string
	Watch         bool
	Overlap       workloadOverlapEvidence
	Passed        []workloadResult
	Benchmark     *benchmarkProgress
}

func (r campaignResult) serviceReady(cp *campaignPause, total int) bool {
	if cp.Built < 1 || cp.Served+cp.Built > total {
		return false
	}
	return (cp.Built+cp.Served == total && r.Builds == "PASS") || (r.Pipeline && cp.Built+cp.Served < total && r.Builds == "IN PROGRESS")
}

func validateActiveHistory(r campaignResult, specs []workloadMatrixSpec) error {
	cp := r.Pause
	a := cp.Active
	if a == nil || a.Started.IsZero() || a.Started.After(cp.At) || cp.Served >= len(specs) {
		return fmt.Errorf("invalid active checkpoint")
	}
	watch := cp.Reason == saveBuildWatch
	if watch {
		if a.Prefetch != nil || a.Media != nil || a.Scale != nil || a.Watch || (cp.Served != 0 && !r.Pipeline) || len(a.Build) < 1 || len(a.Build) > min(2, r.BuildConcurrency) || cp.Served+cp.Built+len(a.Build) > len(specs) || a.Row != specs[cp.Served+cp.Built].Row.ID || r.Builds != "IN PROGRESS" || a.ServiceHash != "" || len(a.Passed) != 0 || a.Benchmark != nil {
			return fmt.Errorf("invalid image watch history")
		}
		for _, id := range a.Build {
			if id.ImageID == "" || id.TaskID == "" || !workloadInstanceIDPattern.MatchString(id.WorkerInstance) || id.LogGroup == "" || id.LogStream == "" {
				return fmt.Errorf("missing original worker identity")
			}
		}
	} else {
		if (cp.Reason != saveService && cp.Reason != saveServiceWatch) || len(a.Build) != 0 || a.ResumeChecked || len(a.ServiceHash) != 64 || !r.serviceReady(cp, len(specs)) || a.Row != specs[cp.Served].Row.ID {
			return fmt.Errorf("invalid active service history")
		}
		if (cp.Reason == saveServiceWatch) != a.Watch || (a.Watch && (len(a.Passed) > 0 || a.Benchmark != nil)) {
			return fmt.Errorf("unfinished startup cannot have results")
		}
		if a.Prefetch != nil {
			if err := validatePrefetch(r, specs, cp); err != nil {
				return err
			}
		}
		if err := a.validatePrefix(specs[cp.Served].Row); err != nil {
			return err
		}
	}
	for i, s := range specs {
		want := "NOT RUN"
		if i < cp.Served {
			want = "PASS"
		} else if !watch && i == cp.Served {
			want = "IN PROGRESS"
		}
		if r.Rows[i].ID != s.Row.ID || r.Rows[i].Status != want {
			return fmt.Errorf("active row history changed")
		}
	}
	return nil
}

func resumePrefix(passed []workloadResult) []workloadResult {
	if len(passed) > 1 && !slices.ContainsFunc(passed, func(r workloadResult) bool { return r.Name == "initial operational privacy and execution dtype" }) {
		return passed[:1]
	}
	return passed
}

func (a *campaignActive) validatePrefix(row workloadMatrixRow) error {
	names := append([]string{"service and resume"}, compatibilityNames(row)...)
	if len(a.Passed) > len(names) {
		return fmt.Errorf("too many service results")
	}
	for i, v := range a.Passed {
		if v.Name != names[i] || v.ID != workloadStepID(names[i]) || v.Status != "PASS" || v.ElapsedMS < 0 {
			return fmt.Errorf("service passes must form an ordered prefix")
		}
	}
	if a.Media != nil && (!a.Media.valid() || a.Scale != nil || a.Benchmark != nil || len(a.Passed) != slices.Index(names, "text-only media rejection and no fetch")) {
		return fmt.Errorf("invalid media history")
	}
	if a.Scale != nil && (!a.Scale.valid() || a.Overlap.Control != row.OverlapControl || len(a.Passed) != slices.Index(names, "two-instance overlap")) {
		return fmt.Errorf("invalid overlap history")
	}
	measured := len(a.Passed) > slices.Index(names, "regional workload measurement")
	if measured && (a.Benchmark == nil || !a.Benchmark.Complete() || a.Benchmark.Run != "") {
		return fmt.Errorf("missing benchmark evidence")
	}
	if len(a.Passed) == len(names) && (a.Overlap.Control != row.OverlapControl || (a.Overlap.State != "restored" && a.Overlap.State != "already-suspended")) {
		return fmt.Errorf("overlap evidence missing")
	}
	if !measured && a.Benchmark != nil && a.Benchmark.Run == "" {
		return fmt.Errorf("missing generator receipt")
	}
	if a.Benchmark != nil && (len(a.Passed) < slices.Index(names, "regional workload measurement") || a.Benchmark.validate() != nil) {
		return fmt.Errorf("invalid benchmark history")
	}
	return nil
}

func activeDigest(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// During a watch LVX Deploy updates progress while keeping the same deployment.
// Bind the entire desired plan, project, network, provider, original deployment
// and unrelated components. Reconcile the watched identities separately.
func (c *sharedWorkloadProject) boundFiles(dir string, a *campaignActive) (string, error) {
	binding, err := campaignBinding(c.project, dir)
	if err != nil || a == nil {
		return binding, err
	}
	if len(a.Build) == 0 && !a.Watch && a.Scale == nil && a.Prefetch == nil {
		return activeDigest([]any{binding, a}), nil
	}
	p, s, err := c.read()
	if err != nil {
		return "", err
	}
	if a.Scale != nil {
		return scaleBinding(c.project, dir, p, s, a)
	}
	return watchBinding(c.project, dir, p, s, a)
}
func watchBinding(project liveAWSProject, dir string, p plan.Project, s state.Project, a *campaignActive) (string, error) {
	s.Meta.UpdatedAt = nil
	s.Images = slices.Clone(s.Images)
	s.Models = slices.Clone(s.Models)
	workers := a.Build
	if a.Prefetch != nil {
		workers = a.Prefetch.Build
	}
	if len(workers) > 0 {
		for i := range s.Images {
			img := &s.Images[i]
			if slices.ContainsFunc(workers, func(w concurrentImageIdentity) bool { return img.ID == w.ImageID }) {
				img.Build.Progress = common.StagingProgress{}
				img.Build.Phase = ""
				img.Build.UpdatedAt = nil
			}
		}
		for i := range s.Models {
			m := &s.Models[i]
			if m.Status == state.ModelStatusStaging {
				m.Staging.Progress = common.StagingProgress{}
				m.Staging.Phase = ""
				m.Staging.UpdatedAt = nil
			}
		}
	}
	digest := activeDigest([]any{project.Dir, dir, project.ProjectID, project.Name, project.AccountID, project.Region, project.Profile, p, s, a})
	if digest == "" {
		return "", fmt.Errorf("cannot bind deployment journal")
	}
	return digest, nil
}

func (c *sharedWorkloadProject) saveActive(reason string, a *campaignActive) error {
	binding, err := c.boundFiles(c.campaignDir, a)
	if err != nil {
		return err
	}
	cp := &campaignPause{Reason: reason, Active: a, At: time.Now().UTC(), Built: len(c.ready), NAT: c.baseline.nat, CacheRepository: c.cacheRepository, Binding: binding}
	if err := c.publish(cp); err != nil {
		return err
	}
	c.active = a
	return recoveryEvent(c.dir, reason, "RECORDED")
}

func (c *sharedWorkloadProject) invalidateActive() error {
	c.active = nil
	return c.publish(nil)
}

func verifyWatchSession(p plan.Project, s state.Project, a *campaignActive) error {
	project, err := repository.MergeProjects(p, s)
	if err != nil {
		return err
	}
	baseline := repository.RuntimeFromState(s)
	report := inflight.DetectInFlight(&project)
	execution, err := planner.BuildExecutionPlan(&project, &baseline, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil || inflight.ClassifyDeploySession(execution, report, &project) != inflight.SessionResume || len(report.ServicesDeleting) != 0 || report.ModelStagingWorkers {
		return fmt.Errorf("deployment journal does not permit a watch-only resume")
	}
	if len(a.Build) > 0 {
		if len(report.ImageBuilds) != len(a.Build) || len(report.ServicesBootstrapping) != 0 {
			return fmt.Errorf("in-flight batch changed")
		}
		for _, item := range report.ImageBuilds {
			if !slices.ContainsFunc(a.Build, func(w concurrentImageIdentity) bool { return w.ImageID == item.ID }) {
				return fmt.Errorf("unexpected pending image")
			}
		}
	} else if len(report.ImageBuilds)+len(report.ModelStaging) != 0 || len(report.ServicesBootstrapping) != 1 || len(p.Services) != 1 || report.ServicesBootstrapping[0].ID != p.Services[0].ID {
		return fmt.Errorf("in-flight service changed")
	}
	return nil
}

func (c *sharedWorkloadProject) restoreActive(ctx context.Context, p plan.Project, s state.Project, specs []workloadMatrixSpec, cp *campaignPause, cleanup bool) error {
	a := cp.Active
	if err := c.checkReadAccess(ctx); err != nil {
		return err
	}
	if !cleanup {
		if a.Watch || a.Scale != nil || len(a.Build) > 0 || a.Prefetch != nil {
			// A resumed watch schedules no new workers. Strictly check the
			// frozen CLI without charging existing GPUs against quota twice.
			result := liveCandidatePreflightRunner(c.h)(ctx)
			if result == nil || result.ExitCode != 0 || result.Err != nil || !strings.Contains(result.Output, "Result: READY") {
				return fmt.Errorf("watch preflight not ready")
			}
		}
		if err := requireAppliedGVTQuota(ctx, c.runner, c.scope, c.ceiling); err != nil {
			return err
		}
	}
	c.active = a
	c.baseline.nat = cp.NAT
	if len(a.Build) > 0 {
		if len(p.Images) != cp.Built+len(a.Build) || len(s.Images) != len(p.Images) || len(p.Services)+len(s.Services)+len(p.Endpoints)+len(p.Keys)+len(s.Endpoints)+len(s.Keys) != 0 {
			return fmt.Errorf("unexpected workload in image recovery")
		}
		for _, spec := range specs[:cp.Served] {
			for _, m := range p.Models {
				if m.Resolved != nil && m.Resolved.Source.HFRepoID()+":"+m.Resolved.Source.HFRevision() == campaignPin(spec) {
					c.models[campaignPin(spec)] = m.ID
				}
			}
			if c.models[campaignPin(spec)] == "" {
				return fmt.Errorf("missing previously staged model")
			}
		}
		for i, spec := range specs[cp.Served : cp.Served+len(p.Images)] {
			j := slices.IndexFunc(p.Images, func(img plan.Image) bool { return img.Name == "qual-"+spec.Row.ID })
			if j < 0 {
				return fmt.Errorf("missing pinned build")
			}
			img := p.Images[j]
			candidate := img
			candidate.OnDeploy = common.ActionCreate
			if validateWorkloadImage(spec, candidate) != nil || img.ModelID == "" || (c.models[campaignPin(spec)] != "" && c.models[campaignPin(spec)] != img.ModelID) {
				return fmt.Errorf("build pin drift")
			}
			c.models[campaignPin(spec)] = img.ModelID
			c.cacheRepository = pullthrough.ECRRepositoryFromUpstream(c.project.ProjectID, img.Resolved.Runtime.UpstreamImageRef)
			c.runtimeDigest = spec.RuntimeDigest
			ids, err := concurrentImageIdentities(s, []plan.Image{img}, i < cp.Built)
			if err != nil {
				return err
			}
			if i < cp.Built {
				c.ready[img.ID] = campaignImage{spec.Row.ID, img, ids[0]}
			} else if requireStableConcurrentImageIdentities(a.Build[i-cp.Built:i-cp.Built+1], ids) != nil {
				return fmt.Errorf("worker or task changed")
			}
		}
		if cleanup {
			return nil
		}
		if err := verifyWatchSession(p, s, a); err != nil {
			return err
		}
		return c.checkWorkers(ctx, a)
	}
	spec := specs[cp.Served]
	graph, err := overlapGraph(p, spec, a)
	if err != nil {
		return err
	}
	if err := c.restoreGenerator(ctx, a, spec, graph.Services[0].ID, cleanup); err != nil {
		return err
	}
	if cleanup {
		return nil
	}
	// Check the retained artifacts and network independently from the one
	// allowed serving branch. Never mutate the actual plan or state.
	bp, bs := p, s
	bp.Services, bp.Endpoints, bp.Keys = nil, nil, nil
	bs.Services, bs.Endpoints, bs.Keys, bs.ActiveDeployment = nil, nil, nil, nil
	if a.Prefetch != nil {
		if err := verifyWatchSession(p, s, a.Prefetch); err != nil {
			return err
		}
		bp, bs, _, err = splitPrefetch(bp, bs, a.Prefetch, specs[cp.Served+cp.Built], cp.Built, specs[:cp.Served])
		if err != nil {
			return err
		}
	}
	if err := c.restoreImages(bp, bs, specs, *cp); err != nil {
		return err
	}
	// A detached worker can already own an AMI. Verify the complete inventory
	// after the watch reconciles it, before issuing more service work.
	if a.Prefetch == nil {
		if err := c.verifyArtifacts(ctx); err != nil {
			return err
		}
	}
	if err := verifyWorkloadSidecar(ctx, c.runner, c.scope, c.repo, c.sidecarHash, c.h.t.TempDir()); err != nil {
		return err
	}
	if a.Scale != nil {
		if err := validateScalePhase(p, s, a.Scale); err != nil {
			return err
		}
		if err := c.verifySharedInventory(ctx, c.baseline); err != nil {
			return err
		}
		if s.ActiveDeployment == nil && p.Services[0].OnDeploy == "" {
			if err := checkWorkloadAudit("scaling-recovery", c.h.RunLiveContext(ctx, "project", "audit")); err != nil {
				return err
			}
		}
		_, err := c.recoverFleet(ctx, s, graph)
		return err
	}
	if a.Prefetch != nil {
		if err := c.verifySharedInventory(ctx, c.baseline); err != nil {
			return err
		}
	} else if cp.Reason == saveServiceWatch {
		if err := verifyWatchSession(p, s, a); err != nil {
			return err
		}
	} else {
		if s.ActiveDeployment != nil {
			return fmt.Errorf("unexpected active deployment")
		}
		if err := c.verifySharedResources(ctx, c.baseline, c.configs[spec.Row.ID]); err != nil {
			return err
		}
	}
	id, err := c.currentService(ctx, graph, cp.Reason == saveServiceWatch)
	if err != nil {
		return err
	}
	want := slices.Clone(id.InstanceIDs)
	if c.generator != nil && c.generator.instanceID != "" {
		want = append(want, c.generator.instanceID)
	}
	if a.Prefetch != nil {
		// The worker may have terminated while the controller was offline.
		got, err := c.activeInstances(ctx)
		if err != nil {
			return err
		}
		if slices.Contains(got, a.Prefetch.Build[0].WorkerInstance) {
			want = append(want, a.Prefetch.Build[0].WorkerInstance)
		}
	}
	return c.verifyActiveInstances(ctx, want)
}

func activeGraph(p plan.Project, spec workloadMatrixSpec) (concurrentServicesScenario, error) {
	for _, img := range p.Images {
		if img.Name == "qual-"+spec.Row.ID {
			p.Images = []plan.Image{img}
			return validateWorkloadServiceGraph(img.ID, spec.Row.InstanceType, 600, p)
		}
	}
	return concurrentServicesScenario{}, fmt.Errorf("missing active image")
}

func (c *sharedWorkloadProject) currentService(ctx context.Context, graph concurrentServicesScenario, watch bool) (concurrentServiceIdentity, error) {
	var zero concurrentServiceIdentity
	_, s, err := c.read()
	if err != nil {
		return zero, err
	}
	if c.active != nil && c.active.Scale != nil {
		return c.recoverFleet(ctx, s, graph)
	}
	ids, err := concurrentServiceIdentities(s, graph, !watch)
	if err != nil || len(ids) != 1 {
		return zero, fmt.Errorf("cannot verify active service")
	}
	instances, err := queryConcurrentServiceASGInstances(ctx, c.runner, c.scope, ids)
	if err != nil {
		return zero, err
	}
	id := ids[0]
	id.InstanceIDs = instances[id.ASGName]
	if len(id.InstanceIDs) != 1 || activeDigest(id) != c.active.ServiceHash {
		return zero, fmt.Errorf("service stack or instance changed")
	}
	if !watch {
		image := c.ready[graph.Image.ID].identity.AMI
		if image == "" {
			return zero, fmt.Errorf("active image missing")
		}
		live, err := c.query(ctx, "ec2", "describe-instances", "--filters", "Name=instance-id,Values="+id.InstanceIDs[0], "Name=image-id,Values="+image, "Name=instance-type,Values="+graph.Services[0].InstanceType, "Name=instance-state-name,Values=running", "--query", "Reservations[].Instances[].InstanceId")
		if err != nil || !slices.Equal(live, id.InstanceIDs) {
			return zero, fmt.Errorf("service hardware or AMI changed")
		}
		targets, err := c.query(ctx, "elbv2", "describe-target-health", "--target-group-arn", id.TargetGroupARN, "--query", "TargetHealthDescriptions[?TargetHealth.State=='healthy'].Target.Id")
		if err != nil || !slices.Equal(targets, id.InstanceIDs) {
			return zero, fmt.Errorf("original service target is not healthy")
		}
	}
	return id, nil
}

func (c *sharedWorkloadProject) verifyActiveInstances(ctx context.Context, want []string) error {
	ids, err := c.activeInstances(ctx)
	slices.Sort(ids)
	slices.Sort(want)
	if err != nil || !slices.Equal(ids, want) {
		return fmt.Errorf("active project inventory differs from the saved service and generator")
	}
	return nil
}

func (c *sharedWorkloadProject) activeInstances(ctx context.Context) ([]string, error) {
	tag := "Name=tag:lvx-deploy:project_id,Values=" + c.project.ProjectID
	return c.query(ctx, "ec2", "describe-instances", "--filters", tag, "Name=instance-state-name,Values=pending,running,stopping,stopped,shutting-down", "--query", "Reservations[].Instances[].InstanceId")
}

func (c *sharedWorkloadProject) checkWorkers(ctx context.Context, a *campaignActive) error {
	ids, err := c.activeInstances(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !slices.ContainsFunc(a.Build, func(w concurrentImageIdentity) bool { return id == w.WorkerInstance }) {
			return fmt.Errorf("unexpected active project instance")
		}
	}
	return nil
}

var generatorRunID = regexp.MustCompile("^[a-f0-9]{32}$")

func (c *sharedWorkloadProject) restoreGenerator(ctx context.Context, a *campaignActive, spec workloadMatrixSpec, serviceID string, cleanup bool) error {
	b := a.Benchmark
	if b == nil {
		return nil
	}
	if err := b.checkCells(c.scope.Region, spec); err != nil {
		return err
	}
	if b.Run == "" {
		return nil
	}
	g := &workloadGenerator{runner: c.runner, scope: c.scope, account: c.project.AccountID, token: b.Run}
	ids, err := g.instances(ctx)
	if err != nil {
		return err
	}
	if len(ids) > 0 && (b.Instance != "" && ids[0] != b.Instance) {
		return fmt.Errorf("generator changed")
	}
	if len(ids) > 0 {
		if !cleanup {
			matching, err := c.query(ctx, "ec2", "describe-instances", "--filters", "Name=instance-id,Values="+ids[0], "Name=instance-type,Values=c6i.large", "Name=tag:lvx-deploy:resource,Values=qualification-generator", "Name=instance-state-name,Values=pending,running", "--query", "Reservations[].Instances[].InstanceId")
			if err != nil || !slices.Equal(ids, matching) {
				return fmt.Errorf("generator hardware or lifecycle changed")
			}
		}
		g.instanceID = ids[0]
	}
	if spec.Row.Gated {
		g.hfRole = defaults.ServiceAWSResourceName(c.project.ProjectID, serviceID)
	}
	c.generator = g
	if cleanup {
		g.launchUncertain = b.Instance == "" && len(ids) == 0
		return nil
	}
	if b.Submitting || (b.Command != "" && len(ids) == 0) {
		return fmt.Errorf("uncertain benchmark command, reconcile before cleanup")
	}
	if b.Instance != "" && len(ids) == 0 && !b.Complete() {
		return fmt.Errorf("generator disappeared during measurement")
	}
	if b.Instance == "" && len(ids) == 0 {
		return fmt.Errorf("cannot verify generator launch, check inventory")
	}
	return nil
}
