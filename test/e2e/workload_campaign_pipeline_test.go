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
	"slices"
	"time"

	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// The normal deploy journal owns the worker. Only the runner's evidence
// contains both receipts. No two CLI writers share a project directory.
func (c *sharedWorkloadProject) saveWorker(w *campaignActive) error {
	if c.active == nil || c.active.ServiceHash == "" {
		return c.saveActive(saveBuildWatch, w)
	}
	if !c.pipeline || c.next == nil || w.Row != c.next.Row.ID {
		return fmt.Errorf("unexpected worker during service")
	}
	next := *c.active
	next.Prefetch = w
	return c.saveActive(saveService, &next)
}

func validatePrefetch(r campaignResult, specs []workloadMatrixSpec, cp *campaignPause) error {
	a := cp.Active
	w := a.Prefetch
	idx := cp.Served + cp.Built
	if !r.Pipeline || r.BuildConcurrency != 2 || (cp.Built < 1 || cp.Built > 2) || idx >= len(specs) || a.Watch || a.Scale != nil ||
		w.Row != specs[idx].Row.ID || len(w.Build) != 1 || w.Started.Before(a.Started) || w.Started.After(cp.At) ||
		w.ServiceHash != "" || w.Watch || w.Media != nil || w.Scale != nil || w.Prefetch != nil || w.Benchmark != nil || len(w.Passed) != 0 ||
		!slices.ContainsFunc(a.Passed, func(v workloadResult) bool { return v.Name == "settled no-op" }) ||
		slices.ContainsFunc(a.Passed, func(v workloadResult) bool { return v.Name == "two-instance overlap" }) || len(r.Phases) == 0 {
		return fmt.Errorf("invalid concurrent build checkpoint")
	}
	last := r.Phases[len(r.Phases)-1]
	id := w.Build[0]
	if last.Name != phaseImages || last.Status != "IN PROGRESS" || !slices.Equal(last.Rows, []string{w.Row}) || id.ImageID == "" ||
		id.TaskID == "" || !workloadInstanceIDPattern.MatchString(id.WorkerInstance) || id.LogGroup == "" || id.LogStream == "" {
		return fmt.Errorf("missing concurrent worker receipt")
	}
	return nil
}

// Work on copies for the original service checks. Never rewrite a detached
// deployment, and never accept an extra worker, image or changed model pin.
func splitPrefetch(p plan.Project, s state.Project, w *campaignActive, spec workloadMatrixSpec, ready int, served []workloadMatrixSpec) (plan.Project, state.Project, plan.Image, error) {
	var img plan.Image
	if w == nil || len(w.Build) != 1 || w.Row != spec.Row.ID {
		return p, s, img, fmt.Errorf("missing queued image")
	}
	id := w.Build[0].ImageID
	for _, v := range p.Images {
		if v.ID == id {
			img = v
		}
	}
	check := img
	check.OnDeploy = common.ActionCreate
	if id == "" || img.Name != "qual-"+w.Row || img.ModelID == "" || validateWorkloadImage(spec, check) != nil {
		return p, s, img, fmt.Errorf("queued image pin changed")
	}
	matches := 0
	for _, observed := range s.Images {
		if observed.ID == id {
			matches++
			if observed.ModelID != img.ModelID || observed.InstanceType != img.InstanceType {
				return p, s, img, fmt.Errorf("queued model or hardware changed")
			}
		}
	}
	seen := make(map[string]bool, len(p.Images))
	for _, v := range p.Images {
		if v.ID == "" || seen[v.ID] {
			return p, s, img, fmt.Errorf("duplicate or missing image identity")
		}
		seen[v.ID] = true
	}
	for _, v := range s.Images {
		if !seen[v.ID] || (v.ID != id && v.Status != state.ImageStatusReady) {
			return p, s, img, fmt.Errorf("unexpected sibling image")
		}
		delete(seen, v.ID)
	}
	if matches != 1 || ready < 1 || ready > 2 || len(p.Images) != ready+1 || len(seen) != 0 {
		return p, s, img, fmt.Errorf("unexpected concurrent image inventory")
	}
	ids, err := concurrentImageIdentities(s, []plan.Image{img}, false)
	if err != nil || requireStableConcurrentImageIdentities(w.Build, ids) != nil {
		return p, s, img, fmt.Errorf("queued worker identity changed")
	}
	p.Images = slices.DeleteFunc(slices.Clone(p.Images), func(v plan.Image) bool { return v.ID == id })
	s.Images = slices.DeleteFunc(slices.Clone(s.Images), func(v state.Image) bool { return v.ID == id })
	// A completed row may still own this model even after its AMI was removed.
	previouslyStaged := slices.ContainsFunc(served, func(s workloadMatrixSpec) bool { return campaignPin(s) == campaignPin(spec) })
	if !previouslyStaged && !slices.ContainsFunc(p.Images, func(v plan.Image) bool { return v.ModelID == img.ModelID }) {
		p.Models = slices.DeleteFunc(slices.Clone(p.Models), func(v plan.Model) bool { return v.ID == img.ModelID })
		s.Models = slices.DeleteFunc(slices.Clone(s.Models), func(v state.Model) bool { return v.ID == img.ModelID })
	}
	return p, s, img, nil
}

func pipelineCapacity(usage liveGVTUsage, current, next workloadMatrixSpec, ceiling int) (bool, error) {
	service, worker := usage.vcpus[current.Row.InstanceType], usage.vcpus[next.Row.InstanceType]
	if service <= 0 || worker <= 0 || usage.used < service || service*current.MaxGPUInstances > current.MaxGVTvCPUs ||
		worker*next.MaxGPUInstances > next.MaxGVTvCPUs || current.MaxGPUInstances != 2 || next.MaxGPUInstances != 2 {
		return false, fmt.Errorf("cannot establish pipeline GPU occupancy")
	}
	return usage.used+worker <= ceiling, nil
}

func (c *sharedWorkloadProject) startPrefetch(parent context.Context, current workloadMatrixSpec) error {
	ctx, cancel := context.WithTimeout(parent, 30*time.Minute)
	defer cancel()
	if stop, err := c.budget.pauseRequested(false); err != nil || stop {
		return err
	}
	if err := c.budget.check(time.Now()); err != nil {
		return err
	}
	if !c.pipeline || c.active == nil || c.active.Prefetch != nil || c.next == nil || c.concurrency != 2 || len(c.ready) < 1 || len(c.ready) > 2 {
		return fmt.Errorf("invalid pipeline admission")
	}
	next := *c.next
	p, s, err := c.read()
	if err != nil || c.verifyImages(p, s) != nil || s.ActiveDeployment != nil {
		return fmt.Errorf("project changed before concurrent build")
	}
	graph, err := activeGraph(p, current)
	if err != nil {
		return err
	}
	id, err := c.currentService(ctx, graph, false)
	if err != nil {
		return err
	}
	if err = c.verifyActiveInstances(ctx, slices.Clone(id.InstanceIDs)); err != nil {
		return err
	}
	usage, err := liveGVTCapacity(ctx, c.runner, c.project, map[string]int{current.Row.InstanceType: 1, next.Row.InstanceType: 1})
	if err != nil {
		return err
	}
	ok, err := pipelineCapacity(usage, current, next, c.ceiling)
	if err != nil {
		return err
	}
	if !ok {
		c.h.t.Logf("Deferring %s until reset because regional headroom is insufficient", next.Row.ID)
		return nil
	}
	if stop, err := c.budget.pauseRequested(false); err != nil || stop {
		return err
	}
	if s.Network.AWS == nil {
		return fmt.Errorf("missing network for queued worker")
	}
	if err = checkQualificationZones(ctx, c.runner, c.scope.Profile, c.scope.Region, p.Network.Foundation.ZoneCount, s.Network.AWS, qualificationTypes([]workloadMatrixSpec{next}, 1)); err != nil {
		return err
	}
	if stop, e := c.budget.pauseRequested(false); e != nil || stop {
		return e
	}
	started := time.Now()
	if err = c.reportBuild("IN PROGRESS", started); err != nil {
		return err
	}
	if c.h.RunLiveContext(ctx, campaignImageArgs(next)...).ExitCode != 0 {
		return fmt.Errorf("plan queued image")
	}
	p, s, err = c.read()
	if err != nil || len(p.Images) != len(c.ready)+1 || len(s.Images) != len(c.ready) {
		return fmt.Errorf("unexpected pipeline plan")
	}
	var img plan.Image
	for _, i := range p.Images {
		if i.Name == "qual-"+next.Row.ID {
			img = i
		}
	}
	if validateWorkloadImage(next, img) != nil || validateLiveComponentID(common.ComponentKindImage, img.ID) != nil || validateLiveComponentID(common.ComponentKindModel, img.ModelID) != nil {
		return fmt.Errorf("unexpected queued image")
	}
	if prior := c.models[campaignPin(next)]; prior != "" && prior != img.ModelID {
		return fmt.Errorf("queued model changed")
	}
	after, err := activeGraph(p, current)
	if err != nil || activeDigest(graph) != activeDigest(after) {
		return fmt.Errorf("service changed while planning queued image")
	}
	cfg := c.configs[current.Row.ID]
	cfg.ServingID = id.ServiceID
	cfg.BuildTypes = map[string]string{img.ID: next.Row.InstanceType}
	cfg.MaxGPUInstances, cfg.MaxGVTvCPUs = 2, c.ceiling
	if err = c.preflight(ctx, cfg); err != nil {
		return err
	}
	if err = c.budget.check(time.Now()); err != nil {
		return err
	}
	_, err = watchWorkloadImages(ctx, c.h, c.repo, []plan.Image{img}, true, c, next.Row.ID, true)
	if err != nil && !errors.Is(err, errActiveExpired) {
		return errors.Join(err, c.reportBuild("FAIL", started))
	}
	return err
}

func (c *sharedWorkloadProject) finishPrefetch(parent context.Context, current workloadMatrixSpec) error {
	if c.active == nil || c.active.Prefetch == nil {
		return nil
	}
	if c.next == nil || !c.pipeline {
		return fmt.Errorf("unexpected concurrent build")
	}
	w := c.active.Prefetch
	next := *c.next
	ctx, cancel := context.WithTimeout(parent, 180*time.Minute)
	defer cancel()
	if err := c.budget.check(time.Now()); err != nil {
		return err
	}
	p, s, err := c.read()
	if err != nil || verifyWatchSession(p, s, w) != nil {
		return fmt.Errorf("cannot resume queued worker")
	}
	bp, bs, img, err := splitPrefetch(p, s, w, next, len(c.ready), c.specs[:c.served])
	if err != nil {
		return err
	}
	if err := c.verifyImages(bp, bs); err != nil {
		return err
	}
	ids, err := runWorkloadImageBatch(ctx, c.h, c.repo, []plan.Image{img}, true, c, next.Row.ID)
	if err != nil {
		return err
	}
	if err = waitForWorkloadWorkerTermination(ctx, c.runner, c.scope, ids[0].WorkerInstance, 10*time.Second); err != nil {
		return err
	}
	c.models[campaignPin(next)] = img.ModelID
	c.ready[img.ID] = campaignImage{next.Row.ID, img, ids[0]}
	p, s, err = c.read()
	if err != nil || c.verifyImages(p, s) != nil || s.ActiveDeployment != nil {
		return fmt.Errorf("queued image did not settle")
	}
	if err = c.verifyArtifacts(ctx); err != nil {
		return err
	}
	if err = verifyWorkloadSidecar(ctx, c.runner, c.scope, c.repo, c.sidecarHash, c.h.t.TempDir()); err != nil {
		return err
	}
	graph, err := activeGraph(p, current)
	if err != nil {
		return err
	}
	if _, err = c.currentService(ctx, graph, false); err != nil {
		return err
	}
	if err = c.verifySharedResources(ctx, c.baseline, c.configs[current.Row.ID]); err != nil {
		return err
	}
	if err = c.reportBuild("PASS", w.Started); err != nil {
		return err
	}
	c.next = nil
	point := *c.active
	point.Prefetch = nil
	return c.saveActive(saveService, &point)
}
