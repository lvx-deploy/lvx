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
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

type overlapPhase string

const (
	fleetOriginal    overlapPhase = "original fleet verified"
	fleetSuspended   overlapPhase = "rebalance suspended"
	fleetUpEdit      overlapPhase = "scale up planned"
	fleetUpRequest   overlapPhase = "scale up requested"
	fleetSecond      overlapPhase = "second instance identified"
	fleetHealthy     overlapPhase = "second instance healthy"
	fleetReviewed    overlapPhase = "second startup verified"
	fleetTested      overlapPhase = "overlap inference passed"
	fleetDownEdit    overlapPhase = "scale down planned"
	fleetDownRequest overlapPhase = "scale down requested"
	fleetOne         overlapPhase = "one instance healthy"
	fleetOneTested   overlapPhase = "single instance inference passed"
	fleetRestoring   overlapPhase = "restoring rebalance"
	fleetRestored    overlapPhase = "rebalance restored"
)

type overlapProgress struct {
	Phase                      overlapPhase
	Original, Second, Survivor string
	WasSuspended               bool
}

func (o overlapProgress) valid() bool {
	if !liveInstancePattern.MatchString(o.Original) {
		return false
	}
	switch o.Phase {
	case fleetOriginal, fleetSuspended, fleetUpEdit, fleetUpRequest:
		return o.Second == "" && o.Survivor == ""
	case fleetSecond, fleetHealthy, fleetReviewed, fleetTested, fleetDownEdit, fleetDownRequest:
		return liveInstancePattern.MatchString(o.Second) && o.Second != o.Original && o.Survivor == ""
	case fleetOne, fleetOneTested, fleetRestoring, fleetRestored:
		return liveInstancePattern.MatchString(o.Second) && o.Second != o.Original && (o.Survivor == o.Second || o.Survivor == o.Original)
	}
	return false
}

type overlapFleet struct {
	Min, Max, Desired  int
	IDs                []string
	Suspended, Healthy bool
}

func (c *sharedWorkloadProject) observeFleet(ctx context.Context, id concurrentServiceIdentity) (overlapFleet, error) {
	var f overlapFleet
	base, err := overlapASGArgs(c.scope, id)
	if err != nil {
		return f, err
	}
	raw, err := c.runner.Run(ctx, "aws", append([]string{"autoscaling", "describe-auto-scaling-groups", "--auto-scaling-group-names", id.ASGName, "--output", "json"}, base...)...)
	if expiredAWSRead(err) && c.holdActive {
		return f, errActiveExpired
	}
	var result struct {
		AutoScalingGroups []struct {
			AutoScalingGroupName              string
			MinSize, MaxSize, DesiredCapacity *int
			SuspendedProcesses                []struct{ ProcessName string }
			Instances                         []struct{ InstanceId, LifecycleState, HealthStatus string }
		}
	}
	if err != nil || len(raw) > maxLiveInventoryOutputBytes || json.Unmarshal(raw, &result) != nil || len(result.AutoScalingGroups) != 1 {
		return f, fmt.Errorf("cannot verify overlap fleet")
	}
	group := result.AutoScalingGroups[0]
	if group.AutoScalingGroupName != id.ASGName || group.MinSize == nil || group.MaxSize == nil || group.DesiredCapacity == nil || group.SuspendedProcesses == nil {
		return f, fmt.Errorf("missing overlap configuration")
	}
	f.Min, f.Max, f.Desired = *group.MinSize, *group.MaxSize, *group.DesiredCapacity
	for _, p := range group.SuspendedProcesses {
		if p.ProcessName == "AZRebalance" {
			f.Suspended = true
		}
	}
	f.Healthy = true
	for _, v := range group.Instances {
		if !liveInstancePattern.MatchString(v.InstanceId) || slices.Contains(f.IDs, v.InstanceId) {
			return f, fmt.Errorf("invalid scaling instance")
		}
		f.IDs = append(f.IDs, v.InstanceId)
		f.Healthy = f.Healthy && v.LifecycleState == "InService" && v.HealthStatus == "Healthy"
	}
	slices.Sort(f.IDs)
	return f, nil
}

func (o overlapProgress) reconcile(f overlapFleet) error {
	if !o.valid() || (len(f.IDs) == 2 && f.IDs[0] == f.IDs[1]) || len(f.IDs) < 1 || len(f.IDs) > 2 || f.Min != f.Max || f.Min != f.Desired || (f.Min != 1 && f.Min != 2) {
		return fmt.Errorf("unapproved overlap capacity")
	}
	if o.WasSuspended && !f.Suspended {
		return fmt.Errorf("operator suspension was lost")
	}
	if !f.Suspended && o.Phase != fleetOriginal && o.Phase != fleetRestoring && o.Phase != fleetRestored {
		return fmt.Errorf("rebalance resumed before scale down")
	}
	if o.Phase == fleetRestored && o.WasSuspended != f.Suspended {
		return fmt.Errorf("rebalance state not restored")
	}
	for _, id := range f.IDs {
		if id != o.Original && id != o.Second && !(o.Phase == fleetUpRequest && f.Desired == 2) {
			return fmt.Errorf("unrecognized overlap instance")
		}
	}
	switch o.Phase {
	case fleetOriginal, fleetSuspended, fleetUpEdit:
		if f.Desired != 1 || len(f.IDs) != 1 || !f.Healthy {
			return fmt.Errorf("original fleet changed")
		}
	case fleetUpRequest:
		if (f.Desired == 1 && len(f.IDs) != 1) || !slices.Contains(f.IDs, o.Original) {
			return fmt.Errorf("lost original instance")
		}
	case fleetDownRequest:
		if f.Desired == 2 && len(f.IDs) != 2 {
			return fmt.Errorf("unexpected loss during scale down")
		}
	case fleetOne, fleetOneTested, fleetRestoring, fleetRestored:
		if f.Desired != 1 || !slices.Equal(f.IDs, []string{o.Survivor}) || !f.Healthy {
			return fmt.Errorf("surviving instance changed")
		}
	default:
		if f.Desired != 2 || len(f.IDs) != 2 || (o.Phase != fleetSecond && !f.Healthy) {
			return fmt.Errorf("two-instance proof no longer valid")
		}
	}
	return nil
}

// Restrict the mutable projection to the one service's scaling operation.
// Recheck journal scope and the actual ASG independently before continuing.
func scaleBinding(project liveAWSProject, dir string, p plan.Project, s state.Project, a *campaignActive) (string, error) {
	if len(p.Services) != 1 || len(s.Services) != 1 || p.Services[0].ID != s.Services[0].ID || s.Services[0].AWS == nil {
		return "", fmt.Errorf("missing overlap service")
	}
	p.Services = slices.Clone(p.Services)
	svc := &p.Services[0]
	n := svc.Scaling.MinInstances
	if n < 1 || n > 2 || n != svc.Scaling.MaxInstances || (svc.OnDeploy != "" && svc.OnDeploy != common.ActionUpdate) {
		return "", fmt.Errorf("unexpected scaling intent")
	}
	if s.ActiveDeployment != nil {
		for _, op := range s.ActiveDeployment.Scope {
			if op.Kind != common.ComponentKindService || op.ID != svc.ID {
				return "", fmt.Errorf("unrelated deployment during overlap")
			}
		}
	}
	svc.Scaling.MinInstances, svc.Scaling.MaxInstances = 1, 1
	svc.OnDeploy = ""
	svc.Meta.UpdatedAt = nil
	p.Meta.UpdatedAt = nil
	s.Meta.UpdatedAt, s.Meta.LastDeployedAt, s.Meta.FirstDeployedAt = nil, nil, nil
	p.Meta.LastDeployedAt, p.Meta.FirstDeployedAt = nil, nil
	s.ActiveDeployment = nil
	s.Services = nil
	return activeDigest([]any{changeProject(project, dir), p, s, a}), nil
}

func overlapGraph(p plan.Project, spec workloadMatrixSpec, a *campaignActive) (concurrentServicesScenario, error) {
	if a != nil && a.Scale != nil {
		if len(p.Services) != 1 {
			return concurrentServicesScenario{}, fmt.Errorf("missing scaling service")
		}
		p.Services = slices.Clone(p.Services)
		p.Services[0].Scaling.MinInstances, p.Services[0].Scaling.MaxInstances = 1, 1
	}
	return activeGraph(p, spec)
}

func (c *sharedWorkloadProject) recoverFleet(ctx context.Context, s state.Project, graph concurrentServicesScenario) (concurrentServiceIdentity, error) {
	var zero concurrentServiceIdentity
	o := c.active.Scale
	if len(s.Services) != 1 {
		return zero, fmt.Errorf("unexpected overlap services")
	}
	if s.Services[0].Status == state.ServiceStatusDeploying {
		if o.Phase != fleetUpRequest && o.Phase != fleetDownRequest && o.Phase != fleetSecond {
			return zero, fmt.Errorf("unexpected scaling operation")
		}
		// Read endpoint and key handles from the same journal even while the
		// service is deploying. The actual session is classified before deploy.
		s.Services = slices.Clone(s.Services)
		s.Services[0].Status = state.ServiceStatusActive
	}
	ids, err := concurrentServiceIdentities(s, graph, true)
	if err != nil || len(ids) != 1 {
		return zero, fmt.Errorf("cannot restore scaling stack")
	}
	id := ids[0]
	id.InstanceIDs = []string{o.Original}
	if activeDigest(id) != c.active.ServiceHash {
		return zero, fmt.Errorf("overlap service changed")
	}
	f, err := c.observeFleet(ctx, id)
	if err != nil {
		return zero, err
	}
	if err := o.reconcile(f); err != nil {
		return zero, err
	}
	if err := c.verifyFleetHardware(ctx, graph.Image.ID, graph.Services[0].InstanceType, f.IDs); err != nil {
		return zero, err
	}
	if err := c.verifyActiveInstances(ctx, f.IDs); err != nil {
		return zero, err
	}
	if o.Phase != fleetUpRequest && o.Phase != fleetDownRequest && o.Phase != fleetSecond {
		wait, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if err := c.waitOverlapTargets(wait, id, f.IDs); err != nil {
			return zero, err
		}
	}
	if o.Survivor != "" {
		id.InstanceIDs = []string{o.Survivor}
	}
	return id, nil
}

func (c *sharedWorkloadProject) verifyFleetHardware(ctx context.Context, imageID, typ string, ids []string) error {
	ami := c.ready[imageID].identity.AMI
	if ami == "" {
		return fmt.Errorf("missing approved image")
	}
	actual, err := c.query(ctx, "ec2", "describe-instances", "--filters", "Name=tag:lvx-deploy:project_id,Values="+c.project.ProjectID, "Name=image-id,Values="+ami, "Name=instance-type,Values="+typ, "Name=instance-state-name,Values=pending,running", "--query", "Reservations[].Instances[].InstanceId")
	slices.Sort(actual)
	if c.holdActive && errors.Is(err, errReadExpired) {
		return errActiveExpired
	}
	if err != nil || !slices.Equal(actual, ids) {
		return fmt.Errorf("overlap hardware, image or membership changed")
	}
	return nil
}

func validateScalePhase(p plan.Project, s state.Project, o *overlapProgress) error {
	if len(p.Services) != 1 {
		return fmt.Errorf("missing overlap intent")
	}
	n := p.Services[0].Scaling.MinInstances
	pending, err := scaleSession(p, s, p.Services[0].ID, n)
	if err != nil {
		return err
	}
	switch o.Phase {
	case fleetUpEdit, fleetUpRequest, fleetSecond:
		if n == 2 {
			return nil
		}
	case fleetDownEdit, fleetDownRequest:
		if n == 1 {
			return nil
		}
	case fleetSuspended:
		if n == 1 && !pending || n == 2 && pending {
			return nil
		}
	case fleetTested:
		if n == 2 && !pending || n == 1 && pending {
			return nil
		}
	case fleetHealthy, fleetReviewed:
		if n == 2 && !pending {
			return nil
		}
	default:
		if n == 1 && !pending {
			return nil
		}
	}
	return fmt.Errorf("unexpected plan for overlap phase")
}

func scaleSession(p plan.Project, s state.Project, id string, target int) (bool, error) {
	if len(p.Services) != 1 || p.Services[0].ID != id || p.Services[0].Scaling.MinInstances != target || p.Services[0].Scaling.MaxInstances != target {
		return false, fmt.Errorf("unexpected scale plan")
	}
	project, err := repository.MergeProjects(p, s)
	if err != nil {
		return false, err
	}
	baseline := repository.RuntimeFromState(s)
	execution, err := planner.BuildExecutionPlan(&project, &baseline, planner.ExecutionPlanOptions{Mode: planner.PlanModeLocal})
	if err != nil {
		return false, err
	}
	report := inflight.DetectInFlight(&project)
	kind := inflight.ClassifyDeploySession(execution, report, &project)
	if kind == inflight.SessionBlocked {
		return false, fmt.Errorf("blocked overlap deployment")
	}
	if kind == inflight.SessionResume {
		if report.ModelStagingWorkers || len(report.ImageBuilds)+len(report.ModelStaging)+len(report.ServicesDeleting) != 0 || len(report.ServicesBootstrapping) != 1 || report.ServicesBootstrapping[0].ID != id {
			return false, fmt.Errorf("unrelated in-flight operation")
		}
		return true, nil
	}
	for _, op := range execution.Operations {
		if op.ComponentID != id || op.ComponentType != common.ComponentKindService || op.Action != common.ActionUpdate {
			return false, fmt.Errorf("unrelated %s %s during scaling", op.ComponentType, op.Action)
		}
	}
	return len(execution.Operations) > 0, nil
}

func (c *sharedWorkloadProject) campaignOverlap(ctx context.Context, id *concurrentServiceIdentity, before func(context.Context) error, review func(context.Context, string) error, api func(context.Context) error, evidence *workloadOverlapEvidence) error {
	if id == nil || evidence == nil || before == nil || review == nil || api == nil || len(id.InstanceIDs) != 1 || evidence.Control != "suspend-az-rebalance" {
		return fmt.Errorf("invalid overlap baseline")
	}
	var o overlapProgress
	save := func(phase overlapPhase) error {
		o.Phase = phase
		a := *c.active
		snapshot := o
		a.Scale = &snapshot
		a.Overlap = *evidence
		if err := c.saveActive(saveService, &a); err != nil {
			return err
		}
		return recoveryEvent(c.dir, string(phase), "RECORDED")
	}
	if c.active.Scale == nil {
		if err := before(ctx); err != nil {
			return err
		}
		fleet, err := c.observeFleet(ctx, *id)
		if err != nil {
			return err
		}
		o = overlapProgress{Phase: fleetOriginal, Original: id.InstanceIDs[0], WasSuspended: fleet.Suspended}
		if err := o.reconcile(fleet); err != nil {
			return err
		}
		if err := save(fleetOriginal); err != nil {
			return err
		}
	} else {
		o = *c.active.Scale
	}
	for {
		if err := errors.Join(ctx.Err(), c.budget.check(time.Now())); err != nil {
			return err
		}
		fleet, err := c.observeFleet(ctx, *id)
		if err != nil {
			return err
		}
		if err := o.reconcile(fleet); err != nil {
			return err
		}
		var next overlapPhase
		switch o.Phase {
		case fleetOriginal:
			if !fleet.Suspended {
				if err := changeOverlapAZRebalance(ctx, c.runner, c.scope, *id, "suspend-processes"); err != nil {
					return err
				}
			}
			evidence.State = "suspended-not-restored"
			if o.WasSuspended {
				evidence.State = "already-suspended"
			}
			next = fleetSuspended
		case fleetSuspended, fleetTested:
			target := 2
			next = fleetUpEdit
			if o.Phase == fleetTested {
				target = 1
				next = fleetDownEdit
			} else if err := before(ctx); err != nil {
				return err
			}
			p, _, err := c.read()
			if err != nil || len(p.Services) != 1 {
				return fmt.Errorf("read overlap intent")
			}
			svc := p.Services[0]
			if svc.Scaling.MinInstances != target {
				if svc.OnDeploy != "" {
					return fmt.Errorf("conflicting scaling intent")
				}
				n := strconv.Itoa(target)
				if c.h.RunLiveContext(ctx, "service", "edit", id.ServiceID, "--min-instances", n, "--max-instances", n, "--yes").ExitCode != 0 {
					return fmt.Errorf("edit overlap capacity")
				}
			}
		case fleetUpEdit, fleetDownEdit:
			next = fleetUpRequest
			if o.Phase == fleetDownEdit {
				next = fleetDownRequest
			}
		case fleetUpRequest, fleetDownRequest, fleetSecond:
			up := o.Phase != fleetDownRequest
			target := 1
			if up {
				target = 2
			}
			p, s, e := c.read()
			if e != nil {
				return e
			}
			pending, e := scaleSession(p, s, id.ServiceID, target)
			if e != nil {
				return e
			}
			if up && o.Second == "" {
				// Detach after provisioning so the second ID is saved even if
				// the startup watch or target health check is interrupted.
				if fleet.Desired == 1 && pending && len(s.Services) == 1 && s.Services[0].Status == state.ServiceStatusActive {
					if err := before(ctx); err != nil {
						return err
					}
					if err := c.deployOverlap(ctx, "--no-wait-services"); err != nil {
						return err
					}
				} else if !pending && fleet.Desired != 2 {
					return fmt.Errorf("missing scale-up intent")
				}
				fleet, e = c.waitFleet(ctx, *id, o, 2, false)
				if e != nil {
					return e
				}
				for _, instance := range fleet.IDs {
					if instance != o.Original {
						o.Second = instance
					}
				}
				if err := save(fleetSecond); err != nil {
					return err
				}
				continue
			}
			if pending {
				// Once AWS has applied the request only an existing watch
				// may still need attention. Never repeat a settled edit.
				if fleet.Desired == target && (len(s.Services) != 1 || s.Services[0].Status != state.ServiceStatusDeploying) {
					return fmt.Errorf("capacity changed without a matching watch")
				}
				if err := c.deployOverlap(ctx, "--wait-services"); err != nil {
					return err
				}
			} else if fleet.Desired != target {
				return fmt.Errorf("local and observed scaling intent disagree")
			}
			fleet, e = c.waitFleet(ctx, *id, o, target, true)
			if e != nil {
				return e
			}
			if err := c.verifyFleetHardware(ctx, p.Services[0].ImageID, p.Services[0].InstanceType, fleet.IDs); err != nil {
				return err
			}
			if err := c.waitOverlapTargets(ctx, *id, fleet.IDs); err != nil {
				return err
			}
			if up {
				next = fleetHealthy
			} else {
				o.Survivor = fleet.IDs[0]
				id.InstanceIDs = []string{o.Survivor}
				next = fleetOne
			}
		case fleetHealthy:
			if err := review(ctx, o.Second); err != nil {
				return err
			}
			next = fleetReviewed
		case fleetReviewed, fleetOne:
			if err := c.waitOverlapTargets(ctx, *id, fleet.IDs); err != nil {
				return err
			}
			if err := api(ctx); err != nil {
				return err
			}
			next = fleetTested
			if o.Phase == fleetOne {
				next = fleetOneTested
			}
		case fleetOneTested:
			next = fleetRestoring
		case fleetRestoring:
			if !o.WasSuspended && fleet.Suspended {
				if err := changeOverlapAZRebalance(ctx, c.runner, c.scope, *id, "resume-processes"); err != nil {
					return err
				}
			}
			if !o.WasSuspended {
				evidence.State = "restored"
			}
			next = fleetRestored
		case fleetRestored:
			id.InstanceIDs = []string{o.Survivor}
			return nil
		default:
			return fmt.Errorf("unknown overlap checkpoint")
		}
		if err := save(next); err != nil {
			return err
		}
	}
}

func (c *sharedWorkloadProject) deployOverlap(ctx context.Context, wait string) error {
	deploy := c.h.RunLiveContextAttached(ctx, "deploy", "--yes", wait)
	if deploy.ExitCode == 0 {
		return nil
	}
	if c.holdActive && campaignSSOFailure(deploy) {
		return errActiveExpired
	}
	return fmt.Errorf("overlap deployment failed")
}

func (c *sharedWorkloadProject) waitFleet(ctx context.Context, id concurrentServiceIdentity, o overlapProgress, target int, healthy bool) (overlapFleet, error) {
	for {
		f, err := c.observeFleet(ctx, id)
		if err != nil {
			return f, err
		}
		if err := o.reconcile(f); err != nil {
			return f, err
		}
		if f.Desired == target && len(f.IDs) == target && (!healthy || f.Healthy) {
			return f, nil
		}
		select {
		case <-ctx.Done():
			return f, ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
}

func (c *sharedWorkloadProject) waitOverlapTargets(ctx context.Context, id concurrentServiceIdentity, want []string) error {
	for {
		live, err := c.query(ctx, "elbv2", "describe-target-health", "--target-group-arn", id.TargetGroupARN, "--query", "TargetHealthDescriptions[?TargetHealth.State=='healthy'].Target.Id")
		if errors.Is(err, errReadExpired) && c.holdActive {
			return errActiveExpired
		}
		if err != nil {
			return err
		}
		slices.Sort(live)
		if slices.Equal(live, want) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
}
