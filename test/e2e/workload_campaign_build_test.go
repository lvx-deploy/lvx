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
	qual "lvx-deploy/qualification/runner"

	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const (
	phaseStage  = "shared model staging"
	phaseImages = "image build and resume"
	phaseVerify = "verify built images"
)

type campaignImage struct {
	row      string
	image    plan.Image
	identity concurrentImageIdentity
}

func campaignPin(s workloadMatrixSpec) string { return s.Row.Model + ":" + s.Revision }

// Preserve the reviewed order. Re-read regional headroom between batches and
// again in strict preflight after the CLI resolves the pending image plans.
func workerRow(s workloadMatrixSpec) qual.Row {
	return qual.Row{ID: s.Row.ID, Instance: s.Row.InstanceType, GPUs: s.MaxGPUInstances, VCPUs: s.MaxGVTvCPUs}
}

func nextCampaignBatch(rows []workloadMatrixSpec, capacity liveGVTUsage, concurrency, ceiling int) ([]workloadMatrixSpec, error) {
	pending := make([]qual.Row, len(rows))
	for i, s := range rows {
		pending[i] = workerRow(s)
	}
	n, err := (qual.Usage{CPU: capacity.vcpus, Used: capacity.used, Limit: ceiling}).Admit(pending, concurrency, capacity.check)
	if err != nil {
		return nil, err
	}
	return rows[:n], nil
}

// A recovered operation already owns its exact worker set. Never resize it
// from a new capacity sample or launch replacement workers on recovery.
func (c *sharedWorkloadProject) admitBatch(parent context.Context, rows []workloadMatrixSpec) (int, error) {
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	if err := c.budget.check(time.Now()); err != nil {
		return 0, err
	}
	if err := c.checkReadAccess(ctx); err != nil {
		return 0, err
	}
	if c.capacity != nil {
		return len(c.capacity.images), nil
	}
	if c.active != nil && len(c.active.Build) > 0 {
		return len(c.active.Build), nil
	}
	types := map[string]int{}
	for _, s := range rows[:min(c.concurrency, len(rows))] {
		types[s.Row.InstanceType]++
	}
	usage, err := liveGVTCapacity(ctx, c.runner, c.project, types)
	if err != nil {
		return 0, err
	}
	batch, err := nextCampaignBatch(rows, usage, c.concurrency, c.ceiling)
	if err != nil {
		return 0, err
	}
	c.h.t.Logf("Admitted %d of %d queued builds with %d of %d regional G/VT vCPUs in use", len(batch), len(rows), usage.used, c.ceiling)
	return len(batch), nil
}

func (c *sharedWorkloadProject) build(ctx context.Context, batch []workloadMatrixSpec, measure measureBuildPhase) error {
	var err error
	watching := c.active != nil && len(c.active.Build) > 0
	ids := make([]string, len(batch))
	for i, s := range batch {
		ids[i] = s.Row.ID
	}
	dir := filepath.Join(c.dir, "build-"+strings.Join(ids, "-"))
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	c.h.t.Setenv(EnvE2EAWSWorkloadEvidence, dir)
	since := time.Now().UTC()
	if watching {
		since = c.active.Started
	}
	if !watching && c.capacity == nil {
		p, s, e := c.read()
		if e != nil || s.Network.AWS == nil {
			return fmt.Errorf("cannot verify shared network zones")
		}
		if e := checkQualificationZones(ctx, c.runner, c.scope.Profile, c.scope.Region, p.Network.Foundation.ZoneCount, s.Network.AWS, qualificationTypes(batch, c.concurrency)); e != nil {
			return e
		}
	}
	// Stage shared weights once so two workers cannot race on the same S3 prefix.
	if !watching && c.capacity == nil && needsSharedStage(batch, c.models) {
		err = measure(phaseStage, ids, func() error { return c.stage(ctx, batch[0]) })
		if err == nil {
			err = measure("verify staged model", ids, func() error { return c.verifyBaseline(ctx) })
		}
		if err == nil {
			if stop, e := c.budget.pauseRequested(false); e != nil {
				return e
			} else if stop {
				return errBatchDrained
			}
		}
	}
	if err == nil {
		start := 0
		if c.capacity != nil {
			start = c.capacity.rejections
			if start == 5 && c.capacity.next.IsZero() {
				// Exhaustion can be revisited only after a fresh, explicit
				// continuation handoff and verified idle inventory.
				start = 0
			} else if start < 1 || start > 4 || c.capacity.next.IsZero() {
				return fmt.Errorf("missing capacity retry receipt")
			}
			if err := waitForCapacity(ctx, c.budget, time.Until(c.capacity.next)); err != nil {
				return err
			}
		}
		err = qual.Retry(start, func() error {
			// Keep the last verified point on disk until the retry can actually start.
			if c.capacity != nil {
				if _, err := c.capacityCheckpoint(ctx); err != nil {
					return err
				}
				if err := waitForCapacity(ctx, c.budget, 0); err != nil {
					return err
				}
			}
			return measure(phaseImages, ids, func() error { return c.buildBatch(ctx, batch) })
		}, func(attempt int, delay time.Duration) error {
			if c.capacity == nil {
				return fmt.Errorf("missing rejected batch")
			}
			c.capacity.rejections = attempt + 1
			if delay > 0 {
				c.capacity.next = time.Now().UTC().Add(delay)
			}
			capture, cancel := context.WithTimeout(ctx, time.Minute)
			defer cancel()
			if err := captureWorkloadEvidence(capture, c.runner, c.scope, c.project.Dir, dir, attempt+2, "worker capacity", "", since, nil, errWorkerCapacity); err != nil {
				return fmt.Errorf("capture capacity failure: %w", err)
			}
			cp, err := c.capacityCheckpoint(ctx)
			if err != nil {
				return err
			}
			if err := c.publish(cp); err != nil {
				return err
			}
			return recoveryEvent(c.dir, saveCapacity, "RECORDED")
		}, func(delay time.Duration) error {
			c.h.t.Logf("No worker launched for %v. Retrying the same batch in %s after idle verification.", ids, delay)
			return waitForCapacity(ctx, c.budget, delay)
		})
	}
	if err == nil {
		err = measure(phaseVerify, ids, func() error { return c.verifyBatch(ctx, batch) })
	}
	if errors.Is(err, errActiveExpired) {
		return err
	}
	capture, cancel := context.WithTimeout(ctx, time.Minute)
	captureErr := captureWorkloadEvidence(capture, c.runner, c.scope, c.project.Dir, dir, 1, "campaign build batch", "", since, nil, err)
	cancel()
	if err != nil || captureErr != nil {
		c.h.t.Logf("Build batch stopped. Check the private checkpoint at %s.", filepath.Join(dir, "001"))
		if captureErr != nil {
			// Recovery repeats the log capture. Never mask an unrelated
			// build or evidence failure with a later credential error.
			if errors.Is(captureErr, errReadExpired) && (err == nil || errors.Is(err, errReadExpired) || errors.Is(err, errBuildSSO)) {
				return errors.Join(err, captureErr)
			}
			return fmt.Errorf("build batch (%v): %w", err, captureErr)
		}
		return err
	}
	return nil
}

func needsSharedStage(batch []workloadMatrixSpec, models map[string]string) bool {
	return len(batch) == 2 && campaignPin(batch[0]) == campaignPin(batch[1]) && models[campaignPin(batch[0])] == ""
}

func (c *sharedWorkloadProject) stage(ctx context.Context, spec workloadMatrixSpec) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Hour)
	defer cancel()
	pin := campaignPin(spec)
	if c.h.RunLiveContext(ctx, "model", "add", pin, "--name", "qual-"+spec.Row.ID, "--yes").ExitCode != 0 {
		return fmt.Errorf("plan shared model")
	}
	p, st, err := c.read()
	if err != nil || len(p.Models) != len(c.models)+1 || len(st.Models) != len(c.models) {
		return fmt.Errorf("unexpected shared staging plan")
	}
	var id string
	for _, m := range p.Models {
		if m.OnDeploy == "" {
			continue
		}
		if id != "" || m.OnDeploy != common.ActionCreate || m.Resolved == nil || m.Resolved.Source.HFRepoID()+":"+m.Resolved.Source.HFRevision() != pin || validateLiveComponentID(common.ComponentKindModel, m.ID) != nil {
			return fmt.Errorf("unexpected model staging intent")
		}
		id = m.ID
	}
	if id == "" {
		return fmt.Errorf("shared model missing from plan")
	}
	if err := c.verifyImages(p, st); err != nil {
		return err
	}
	cfg := c.base
	cfg.RequireStagingQuota = true
	if err := c.preflight(ctx, cfg); err != nil {
		return err
	}
	if c.h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services").ExitCode != 0 {
		return fmt.Errorf("stage shared weights")
	}
	c.models[pin] = id
	return nil
}

func (c *sharedWorkloadProject) buildBatch(ctx context.Context, batch []workloadMatrixSpec) error {
	ctx, cancel := context.WithTimeout(ctx, 180*time.Minute)
	defer cancel()
	cfg := c.base
	cfg.MaxGPUInstances, cfg.MaxGVTvCPUs = len(batch), c.ceiling
	cfg.BuildTypes = map[string]string{}
	images := make([]plan.Image, 0, len(batch))
	if c.capacity != nil {
		images = c.capacity.images
		c.capacity = nil
	} else if c.active != nil {
		p, s, err := c.read()
		if err != nil || verifyWatchSession(p, s, c.active) != nil {
			return fmt.Errorf("refuse to apply a new build during recovery")
		}
		for _, w := range c.active.Build {
			for _, img := range p.Images {
				if img.ID == w.ImageID {
					images = append(images, img)
				}
			}
		}
		if len(images) != len(batch) {
			return fmt.Errorf("incomplete recovered batch")
		}
	} else {
		for i, spec := range batch {
			if c.h.RunLiveContext(ctx, campaignImageArgs(spec)...).ExitCode != 0 {
				return fmt.Errorf("plan pinned image for %s", spec.Row.ID)
			}
			p, st, err := c.read()
			if err != nil || len(p.Images) != len(c.ready)+i+1 || len(st.Images) != len(c.ready) || len(p.Services)+len(p.Endpoints)+len(p.Keys) != 0 {
				return fmt.Errorf("unexpected campaign image plan")
			}
			var image plan.Image
			for _, img := range p.Images {
				if img.Name == "qual-"+spec.Row.ID {
					image = img
				}
			}
			if err := validateWorkloadImage(spec, image); err != nil {
				return err
			}
			if validateLiveComponentID(common.ComponentKindImage, image.ID) != nil || validateLiveComponentID(common.ComponentKindModel, image.ModelID) != nil {
				return fmt.Errorf("invalid image or model ID")
			}
			pin := campaignPin(spec)
			if id := c.models[pin]; id != "" && id != image.ModelID {
				return fmt.Errorf("matching weights were not reused")
			}
			c.models[pin] = image.ModelID
			cfg.BuildTypes[image.ID] = spec.Row.InstanceType
			images = append(images, image)
		}
		if err := c.preflight(ctx, cfg); err != nil {
			return err
		}
	}
	identities, err := runWorkloadImageBatch(ctx, c.h, c.repo, images, true, c, batch[0].Row.ID)
	if err != nil {
		if err == errWorkerCapacity {
			c.capacity = &capacityBatch{images: images}
		}
		return err
	}
	c.cacheRepository = pullthrough.ECRRepositoryFromUpstream(c.project.ProjectID, images[0].Resolved.Runtime.UpstreamImageRef)
	c.runtimeDigest = batch[0].RuntimeDigest
	c.active = nil
	for i, id := range identities {
		c.ready[id.ImageID] = campaignImage{batch[i].Row.ID, images[i], id}
	}
	return nil
}

func (c *sharedWorkloadProject) verifyBatch(ctx context.Context, batch []workloadMatrixSpec) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if err := verifyWorkloadSidecar(ctx, c.runner, c.scope, c.repo, c.sidecarHash, c.h.t.TempDir()); err != nil {
		return err
	}
	for _, spec := range batch {
		var worker string
		for _, image := range c.ready {
			if image.row == spec.Row.ID {
				worker = image.identity.WorkerInstance
			}
		}
		if err := waitForWorkloadWorkerTermination(ctx, c.runner, c.scope, worker, 10*time.Second); err != nil {
			return err
		}
	}
	err := c.verifyBaseline(ctx)
	if errors.Is(err, errCampaignSSO) {
		err = errors.Join(errBuildSSO, err)
	}
	if errors.Is(err, errRecordedAudit) {
		err = errors.Join(errBuildAudit, err)
	}
	return err
}

// A retained image is allowed only when both the plan and observed artifacts
// still match the build. Never filter unverified siblings out of a service plan.
func (c *sharedWorkloadProject) verifyImages(p plan.Project, st state.Project) error {
	if len(p.Images) != len(c.ready) || len(st.Images) != len(c.ready) {
		return fmt.Errorf("unexpected campaign image count")
	}
	seen := map[string]bool{}
	for _, img := range p.Images {
		b, ok := c.ready[img.ID]
		if !ok || seen[img.ID] || img.OnDeploy != "" || img.ModelID != b.image.ModelID || img.InstanceType != b.image.InstanceType ||
			img.Resolved == nil || b.image.Resolved == nil || img.Resolved.Fingerprint != b.image.Resolved.Fingerprint ||
			img.Resolved.Runtime.Digest != b.image.Resolved.Runtime.Digest || !maps.Equal(img.Inference.RuntimeArgs, b.image.Inference.RuntimeArgs) {
			return fmt.Errorf("retained image plan drift")
		}
		seen[img.ID] = true
		for _, si := range st.Images {
			if si.ID == img.ID && (si.ModelID != img.ModelID || si.InstanceType != img.InstanceType) {
				return fmt.Errorf("retained image hardware or model changed")
			}
		}
		obs := observeLiveImage(st, img.ID)
		if !obs.Succeeded() || obs.AMI != b.identity.AMI || !slices.Equal(obs.SnapshotIDs, b.identity.SnapshotIDs) {
			return fmt.Errorf("retained AMI or snapshot changed")
		}
	}
	return nil
}
