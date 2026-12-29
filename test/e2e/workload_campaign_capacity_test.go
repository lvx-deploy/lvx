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
	"reflect"
	"slices"
	"strings"
	"time"

	"lvx-deploy/internal/deploy/inflight"
	"lvx-deploy/internal/planner"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const (
	envPauseCapacity = "LVX_E2E_AWS_CAMPAIGN_PAUSE_ON_CAPACITY"
	saveCapacity     = "image workers awaiting capacity"
)

var (
	errWorkerCapacity    = errors.New("image worker blocked by insufficient EC2 capacity")
	errCapacityExhausted = errors.New("EC2 capacity retries exhausted before image launch")
	errCapacityPause     = errors.New("pause requested while awaiting EC2 capacity")
	capacityDelays       = []time.Duration{2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute}
)

type capacityBatch struct {
	images  []plan.Image
	binding string
}

// Validate the exact CREATEs before projecting the settled baseline on copies.
// Do not edit a failed task, clear a journal or replay a partially launched batch.
func capacityBaseline(p plan.Project, s state.Project, images []plan.Image) (plan.Project, state.Project, error) {
	fail := func() (plan.Project, state.Project, error) {
		return plan.Project{}, state.Project{}, fmt.Errorf("cannot prove an unlaunched image batch blocked solely by capacity")
	}
	if len(images) < 1 || len(images) > 2 || s.ActiveDeployment == nil || p.Network.Foundation.ZoneCount < 3 || p.Network.Foundation.ZoneCount > 4 {
		return fail()
	}
	project, err := repository.MergeProjects(p, s)
	if err != nil || inflight.DetectInFlight(&project).Any() {
		return fail()
	}
	pending := map[string]plan.Image{}
	models := map[string]bool{}
	for _, img := range images {
		if img.ID == "" || img.ModelID == "" || img.OnDeploy != common.ActionCreate || pending[img.ID].ID != "" {
			return fail()
		}
		pending[img.ID] = img
		models[img.ModelID] = true
	}
	seen := map[string]bool{}
	for _, op := range s.ActiveDeployment.Scope {
		if op.Action != "apply" || seen[op.ID] {
			return fail()
		}
		auth := op.Kind == common.ComponentKindAuthBinaries && op.ID == planner.LvxAuthBinariesComponentID
		image := op.Kind == common.ComponentKindImage && pending[op.ID].ID != ""
		if !auth && !image {
			return fail()
		}
		seen[op.ID] = true
	}
	for _, img := range images {
		if !seen[img.ID] {
			return fail()
		}
	}
	seen = map[string]bool{}
	var settled []plan.Image
	for _, img := range p.Images {
		want, ok := pending[img.ID]
		if !ok {
			if img.OnDeploy != "" {
				return fail()
			}
			settled = append(settled, img)
			continue
		}
		if seen[img.ID] || !reflect.DeepEqual(want, img) {
			return fail()
		}
		seen[img.ID] = true
	}
	if len(seen) != len(images) {
		return fail()
	}
	var ready []state.Image
	blocked := false
	for _, img := range s.Images {
		want, ok := pending[img.ID]
		if !ok {
			ready = append(ready, img)
			continue
		}
		if !seen[img.ID] || img.ModelID != want.ModelID || img.InstanceType != want.InstanceType || img.AWS != nil {
			return fail()
		}
		delete(seen, img.ID)
		b := img.Build
		if img.Status == state.ImageStatusBuilding && reflect.ValueOf(b).IsZero() {
			continue
		}
		prefix := fmt.Sprintf("RunInstances failed: insufficient instance capacity in all %d public subnet(s) tried: ", p.Network.Foundation.ZoneCount)
		if img.Status != state.ImageStatusError || b.Worker != nil || b.Status != common.StagingTaskStatusFailed || b.Phase != common.StagingPhaseWarming ||
			b.Error == nil || !b.Error.Retryable || !strings.HasPrefix(b.Error.Message, prefix) || !strings.Contains(b.Error.Message, "api error InsufficientInstanceCapacity:") ||
			b.Destination.AMIID != "" || len(b.Destination.RootSnapshotIDs) != 0 || b.Destination.BuiltAt != "" || b.TaskID == "" || b.CompletedAt != nil {
			return fail()
		}
		blocked = true
	}
	if !blocked || len(seen) != 0 {
		return fail()
	}
	var retained []state.Model
	for _, m := range s.Models {
		if !models[m.ID] || m.Status == state.ModelStatusReady {
			delete(models, m.ID)
			retained = append(retained, m)
			continue
		}
		staging := m.Staging
		staging.UpdatedAt = nil
		if m.Status != state.ModelStatusStaging || m.AWS != nil || !state.ComponentMetaEmpty(m.Meta) || !reflect.ValueOf(staging).IsZero() {
			return fail()
		}
		delete(models, m.ID)
	}
	if len(models) != 0 {
		return fail()
	}
	p.Images, s.Images, s.Models, s.ActiveDeployment = settled, ready, retained, nil
	return p, s, nil
}

// Reconstruct the batch in reviewed order. The waiting project may already
// contain verified AMIs and explicitly staged shared weights.
func (c *sharedWorkloadProject) restoreCapacity(p plan.Project, s state.Project, cp *campaignPause) error {
	n := len(p.Images) - cp.Built
	if n != cp.Pending || n < 1 || n > min(2, c.concurrency) || cp.Built < 0 || cp.Served < 0 || cp.Served+cp.Built+n > len(c.specs) || (cp.Served != 0 && !c.pipeline) {
		return fmt.Errorf("invalid capacity checkpoint size")
	}
	batch := c.specs[cp.Served+cp.Built : cp.Served+cp.Built+n]
	var images []plan.Image
	for _, spec := range batch {
		for _, img := range p.Images {
			if img.Name != "qual-"+spec.Row.ID {
				continue
			}
			if err := validateWorkloadImage(spec, img); err != nil {
				return err
			}
			images = append(images, img)
		}
	}
	if len(images) != n {
		return fmt.Errorf("pending capacity rows changed")
	}
	baseP, baseS, err := capacityBaseline(p, s, images)
	if err != nil {
		return err
	}
	base := *cp
	if needsSharedStage(batch, nil) {
		base.Reason = saveStage
	}
	if err := c.restoreImages(baseP, baseS, c.specs, base); err != nil {
		return err
	}
	for i, img := range images {
		pin := campaignPin(batch[i])
		if id := c.models[pin]; id != "" && id != img.ModelID {
			return fmt.Errorf("pending image changed model")
		}
		c.models[pin] = img.ModelID
	}
	c.capacity = &capacityBatch{images, cp.Binding}
	return nil
}

func (c *sharedWorkloadProject) verifyCapacity(ctx context.Context, cp *campaignPause) error {
	if c.capacity == nil || c.generator != nil || cp.NAT == "" || cp.Binding == "" || cp.Binding != c.capacity.binding {
		return fmt.Errorf("unbound capacity checkpoint")
	}
	if err := errors.Join(ctx.Err(), c.budget.check(time.Now())); err != nil {
		return err
	}
	if err := c.verifyIdleInventory(ctx); err != nil {
		return err
	}
	if err := c.verifySharedInventory(ctx, c.baseline); err != nil {
		return err
	}
	if err := checkWorkloadAudit("shared", c.h.RunLiveContext(ctx, "project", "audit")); err != nil {
		return err
	}
	if err := requireAppliedGVTQuota(ctx, c.runner, c.scope, c.ceiling); err != nil {
		return err
	}
	p, s, err := c.read()
	if err != nil {
		return err
	}
	if s.Network.AWS == nil {
		return fmt.Errorf("missing campaign network")
	}
	if err := checkQualificationZones(ctx, c.runner, c.scope.Profile, c.scope.Region, p.Network.Foundation.ZoneCount, s.Network.AWS, qualificationTypes(c.specs, c.concurrency)); err != nil {
		return err
	}
	if cp.Built > 0 {
		if err := verifyWorkloadSidecar(ctx, c.runner, c.scope, c.repo, c.sidecarHash, c.h.t.TempDir()); err != nil {
			return err
		}
	}
	if err := c.capacityPreflight(ctx); err != nil {
		return err
	}
	if binding, err := campaignBinding(c.project, c.campaignDir); err != nil || binding != cp.Binding {
		return fmt.Errorf("capacity checkpoint changed during verification")
	}
	return errors.Join(ctx.Err(), c.budget.check(time.Now()))
}

func (c *sharedWorkloadProject) capacityCheckpoint(ctx context.Context) (*campaignPause, error) {
	if c.capacity == nil {
		return nil, fmt.Errorf("no capacity batch")
	}
	binding, err := campaignBinding(c.project, c.campaignDir)
	if err != nil || (c.capacity.binding != "" && binding != c.capacity.binding) {
		return nil, fmt.Errorf("capacity project changed")
	}
	cp := &campaignPause{Reason: saveCapacity, Served: c.served, Pending: len(c.capacity.images), At: time.Now().UTC(), NAT: c.baseline.nat, Built: len(c.ready), Binding: binding, CacheRepository: c.cacheRepository}
	p, s, err := c.read()
	if err != nil {
		return nil, err
	}
	if _, _, err := capacityBaseline(p, s, c.capacity.images); err != nil {
		return nil, err
	}
	// Rebuild indexes on a copy so a failed check cannot replace our baseline.
	copyProject := *c
	copyProject.ready = map[string]campaignImage{}
	copyProject.models = map[string]string{}
	if err := copyProject.restoreCapacity(p, s, cp); err != nil {
		return nil, err
	}
	if !slices.EqualFunc(copyProject.capacity.images, c.capacity.images, func(a, b plan.Image) bool { return a.ID == b.ID }) {
		return nil, fmt.Errorf("capacity batch order changed")
	}
	for id, prior := range c.ready {
		got := copyProject.ready[id]
		if prior.identity.AMI != got.identity.AMI || !sameSnapshotSet(prior.identity.SnapshotIDs, got.identity.SnapshotIDs) {
			return nil, fmt.Errorf("earlier build changed")
		}
	}
	if err := copyProject.verifyCapacity(ctx, cp); err != nil {
		return nil, err
	}
	c.capacity.binding = binding
	return cp, nil
}

// Check the work window so a pause during a long
// backoff never submits the next batch. Cancellation and abort win.
func waitForCapacity(ctx context.Context, b workloadBudget, delay time.Duration) error {
	end := time.Now().Add(delay)
	for {
		if err := errors.Join(ctx.Err(), b.check(time.Now())); err != nil {
			return err
		}
		if stop, err := b.pauseRequested(false); err != nil {
			return err
		} else if stop {
			return errCapacityPause
		}
		remaining := time.Until(end)
		if remaining <= 0 {
			return nil
		}
		if err := waitForLivePoll(ctx, min(remaining, 5*time.Second)); err != nil {
			return err
		}
	}
}

// Only the launch failure itself is retryable. A wrapped error can include
// a recording or cleanup failure and must stop the campaign.
func retryCapacity(launch func() error, checkpoint func(int) error, wait func(time.Duration) error) error {
	for attempt := 0; ; attempt++ {
		if err := launch(); err != errWorkerCapacity {
			return err
		}
		if err := checkpoint(attempt); err != nil {
			return err
		}
		if attempt == len(capacityDelays) {
			return errCapacityExhausted
		}
		if err := wait(capacityDelays[attempt]); err != nil {
			return err
		}
	}
}

func (c *sharedWorkloadProject) capacityPreflight(ctx context.Context) error {
	cfg := c.base
	cfg.MaxGPUInstances, cfg.MaxGVTvCPUs = len(c.capacity.images), c.ceiling
	cfg.BuildTypes = map[string]string{}
	for _, im := range c.capacity.images {
		cfg.BuildTypes[im.ID] = im.InstanceType
	}
	return c.preflight(ctx, cfg)
}

// A stale capacity error in state cannot authorize retrying a different failure.
func capacityLaunchFailure(r *CmdResult) bool {
	return r != nil && r.ExitCode > 0 && strings.Contains(r.Output, "RunInstances failed: insufficient instance capacity in all ") &&
		strings.Contains(r.Output, "api error InsufficientInstanceCapacity:") &&
		!strings.Contains(r.Output, "resume in-flight deployment watch") &&
		!strings.Contains(r.Output, "Deployment complete") && !strings.Contains(r.Output, "Image build complete")
}
