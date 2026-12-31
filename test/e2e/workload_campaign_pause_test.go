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
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/pullthrough"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types/common"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

const (
	envDeferVerification = "LVX_E2E_AWS_CAMPAIGN_DEFER_VERIFICATION"
	saveNetwork          = "shared network ready"
	saveStage            = "shared model staged"
	saveImages           = "image batch ready"
	saveVerified         = "image batch verified"
	saveReset            = "service reset verified"
	pauseOperator        = "operator requested"
	pauseBuildSSO        = "SSO expired after build"
	pauseResetSSO        = "SSO expired during reset verification"
	pauseBeforeRowSSO    = "SSO expired before service"
	envCampaignAction    = "LVX_E2E_AWS_CAMPAIGN_ACTION"
	envCampaignRetain    = "LVX_E2E_AWS_CAMPAIGN_RETAIN"
)

var (
	errReadExpired         = errors.New("AWS credentials expired during read-only verification")
	errVerificationPending = errors.New("VERIFICATION REQUIRED: worker termination and costs may be unverified. Sign in and inspect this project before recovery or cleanup")
	errBatchDrained        = errors.New("operator pause after verified build batch")
	errCampaignSSO         = errors.New("campaign preflight needs AWS SSO sign-in")
	errBuildSSO            = errors.New("post-build verification needs AWS SSO sign-in")
	errResetSSO            = errors.New("row removal verified, shared verification needs AWS SSO sign-in")
	errCampaignPaused      = errors.New("PAUSED: project retained without a timer, AWS charges continue. Explicitly resume or clean up this workspace")
	errRecordedAudit       = errors.New("shared audit diagnostic saved")
	errBuildAudit          = errors.New("post-build audit blocked")
)

func campaignControls(action, retain string) error {
	if action != "" && action != "resume" && action != "recover" && action != "cleanup" {
		return fmt.Errorf("expected campaign action resume, recover, cleanup or unset")
	}
	if retain != "" && (action == "cleanup" || (!pauseOnAudit(retain) && !pauseOnSSO(retain))) {
		return fmt.Errorf("expected retention on-audit-failure, after-builds, on-sso-expiry or on-audit-or-sso, unset for cleanup")
	}
	return nil
}

// Only the fixed categories returned by execLiveProcessRunner qualify.
// Generic credential failures, timeouts and permission denials are not expiry.
func expiredAWSRead(err error) bool {
	return err != nil && (strings.HasSuffix(err.Error(), "(expired AWS credentials)") || strings.HasSuffix(err.Error(), "(expired AWS SSO session)"))
}

func pauseOnAudit(retain string) bool {
	return retain == "on-audit-failure" || retain == "after-builds" || retain == "on-audit-or-sso"
}

func pauseOnSSO(retain string) bool {
	return retain == "on-sso-expiry" || retain == "on-audit-or-sso"
}

// Match only the frozen CLI's credential-resolution diagnostic. A timeout,
// permission error or unrelated failed check must never authorize retention.
func campaignSSOFailure(r *CmdResult) bool {
	return r != nil && r.ExitCode > 0 && strings.Contains(r.Output, "Credential Resolution") &&
		strings.Contains(r.Output, "AWS SSO session expired or not logged in") && (strings.Contains(r.Output, "Result: NOT READY") || strings.Contains(r.Output, "Result: FAILED"))
}

// An advisory lock lasts for the entire invocation, including the ownership checks.
// Lock the real project so a different evidence path cannot bypass the lock.
func lockCampaignProject(dir string) (*os.File, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, fmt.Errorf("cannot exclusively lock the qualification project")
	}
	return f, nil
}

// Keep the resume token inside the atomically replaced campaign result.
// No local profiles, credentials, environment dumps or serialized projects.
type campaignPause struct {
	Rejections      int
	RetryAt         time.Time
	Pending         int             `json:",omitempty"`
	Change          *campaignChange `json:",omitempty"`
	Active          *campaignActive `json:",omitempty"`
	Reason          string
	At              time.Time
	Built           int      // Remaining AMIs, subject to live verification on every continuation.
	Workers         []string `json:",omitempty"`
	CacheRepository string   `json:",omitempty"`
	Served          int
	Binding, NAT    string
	Budget          workloadBudget
}

func campaignBinding(project liveAWSProject, dir string) (string, error) {
	h := sha256.New()
	if err := json.NewEncoder(h).Encode([]string{project.Dir, dir, project.ProjectID, project.Name, project.AccountID, project.Region, project.Profile}); err != nil {
		return "", err
	}
	for _, name := range []string{defaults.PlanFileName, defaults.StateFileName} {
		path := filepath.Join(project.Dir, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("expected regular project files")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(data)
		h.Write(sum[:])
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func (c *sharedWorkloadProject) readPause(dir string, specs []workloadMatrixSpec, action string) (campaignResult, error) {
	var r campaignResult
	path := filepath.Join(dir, "campaign.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
		return r, fmt.Errorf("missing or unsafe private campaign checkpoint")
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &r) != nil || (r.Pause == nil) == (r.Savepoint == nil) {
		return r, fmt.Errorf("campaign has no unique continuation point")
	}
	if err := qual.Continuation(action, r.Pause != nil, r.Savepoint != nil, r.Savepoint != nil && r.Savepoint.Reason == saveCleanup); err != nil {
		return r, err
	}
	if r.Savepoint != nil {
		switch r.Savepoint.Reason {
		case saveCapacity, saveNetwork, saveStage, saveImages, saveVerified, saveReset, saveBuildWatch, saveServiceWatch, saveService, saveSetup, saveRemoval, saveCleanup:
		default:
			return r, fmt.Errorf("unexpected recovery boundary")
		}
		// Normalize only the in-memory copy. Never promote a savepoint on disk.
		r.Pause, r.Savepoint = r.Savepoint, nil
	} else if action == "recover" || r.Pause.Active != nil || r.Pause.Change != nil {
		return r, fmt.Errorf("use resume for an idle pause")
	}
	cp := r.Pause
	if cp.Change == nil {
		binding, err := c.boundFiles(dir, cp.Active)
		if err != nil || binding != cp.Binding || cp.NAT == "" || r.Setup != "PASS" || r.Teardown != "NOT RUN" {
			return r, fmt.Errorf("paused candidate, project or build settings changed")
		}
	} else if cp.Reason == saveCleanup && action != "cleanup" {
		return r, fmt.Errorf("teardown can only continue with cleanup")
	}
	// On continuation an omitted override inherits the recorded choice.
	// A prior build-only stop must not silently switch scheduling modes.
	if c.inheritSchedule && !r.Pipeline {
		c.pipeline = false
	}
	if cp.Built < 0 || cp.Built > len(specs) || len(r.Rows) != len(specs) ||
		r.Commit != strings.TrimSpace(string(c.commit)) || r.ManifestSHA256 != specs[0].ManifestSHA256 ||
		r.CLIHash != c.cliHash || r.SidecarHash != c.sidecarHash || r.BuildConcurrency != c.concurrency || r.Pipeline != c.pipeline {
		return r, fmt.Errorf("paused candidate, project or build settings changed")
	}
	if err := validatePauseHistory(r, specs); err != nil {
		return r, err
	}
	if cp.At.IsZero() || !c.budget.Started.After(cp.At) {
		return r, fmt.Errorf("a new approved budget starting after the pause is required")
	}
	// Keep every failed recheck and the original result, even across repeated resumes.
	attempt, err := os.MkdirTemp(dir, "continuation-")
	if err != nil {
		return r, err
	}
	if err := os.WriteFile(filepath.Join(attempt, "prior-campaign.json"), data, 0600); err != nil {
		return r, err
	}
	c.dir = attempt
	r.PreviousAttempt = filepath.Base(attempt)
	return r, nil
}

// Only rows whose images were removed can precede the retained suffix.
// A blocked reset still needs the full live baseline check on resume.
func validatePauseHistory(r campaignResult, specs []workloadMatrixSpec) error {
	cp := r.Pause
	if cp != nil && cp.Change != nil {
		return validateChangeHistory(r, specs)
	}
	if cp == nil || len(r.Rows) != len(specs) || cp.Served < 0 || cp.Served > len(specs) || cp.Built < 0 || cp.Built > len(specs)-cp.Served {
		return fmt.Errorf("invalid retained row counts")
	}
	if cp.Active != nil || cp.Reason == saveBuildWatch || cp.Reason == saveServiceWatch || cp.Reason == saveService {
		return validateActiveHistory(r, specs)
	}
	if cp.Built == 0 && cp.Reason != saveCapacity && cp.Reason != saveNetwork && cp.Reason != saveStage && cp.Reason != saveReset && cp.Reason != pauseResetSSO {
		return fmt.Errorf("missing retained image")
	}
	partial := r.Pipeline && r.Builds == "IN PROGRESS" && cp.Served+cp.Built < len(specs)
	valid := false
	switch cp.Reason {
	case saveCapacity:
		valid = (cp.Served == 0 || r.Pipeline) && cp.Served+cp.Built < len(specs) && (r.Builds == "IN PROGRESS" || r.Builds == "PAUSED") && len(r.Phases) > 0
		if valid {
			phases := r.Phases
			for len(phases) > 1 && phases[len(phases)-1].Name == "retained project verification" && phases[len(phases)-1].Status == "PASS" {
				phases = phases[:len(phases)-1]
			}
			last := phases[len(phases)-1]
			valid = last.Name == phaseImages && last.Status == "BLOCKED" && len(last.Rows) > 0 && len(last.Rows) == cp.Pending && len(last.Rows) <= min(2, r.BuildConcurrency) && cp.Served+cp.Built+len(last.Rows) <= len(specs)
			for i, id := range last.Rows {
				if !valid || id != specs[cp.Served+cp.Built+i].Row.ID {
					return fmt.Errorf("capacity batch changed")
				}
			}
		}
	case saveNetwork:
		valid = cp.Built == 0 && cp.Served == 0
	case saveStage:
		offset := cp.Served + cp.Built
		valid = (cp.Served == 0 || r.Pipeline) && offset+1 < len(specs) && needsSharedStage(specs[offset:offset+2], nil)
	case saveImages, saveVerified:
		valid = (cp.Served == 0 || (r.Pipeline && (r.Builds == "IN PROGRESS" || (r.Builds == "PASS" && cp.Served+cp.Built == len(specs))))) && cp.Built > 0
	case saveReset:
		valid = cp.Served > 0 && ((cp.Served+cp.Built == len(specs) && r.Builds == "PASS") || partial)
	case pauseOperator:
		valid = partial || (r.Builds == "PASS" && cp.Built == len(specs)-cp.Served) ||
			(r.Builds == "PAUSED" && cp.Served == 0 && cp.Built < len(specs))
	case "builds complete":
		valid = cp.Served == 0 && cp.Built == len(specs) && r.Builds == "PASS"
	case "audit failed", pauseBuildSSO:
		valid = (cp.Served == 0 || r.Pipeline) && r.Builds == "FAIL"
	case pauseBeforeRowSSO, pauseResetSSO:
		valid = (partial || (cp.Built == len(specs)-cp.Served && r.Builds == "PASS")) && (cp.Reason != pauseResetSSO || cp.Served > 0)
	}
	if !valid {
		return fmt.Errorf("invalid campaign pause point")
	}
	for i, s := range specs {
		want := "NOT RUN"
		if i < cp.Served {
			want = "PASS"
		}
		if i == cp.Served-1 && cp.Reason == pauseResetSSO {
			want = "BLOCKED"
		}
		if r.Rows[i].ID != s.Row.ID || r.Rows[i].Status != want {
			return fmt.Errorf("campaign order or service history changed")
		}
	}
	return nil
}

// Rebuild only the in-memory indexes. The original live plan and state remain authoritative.
func (c *sharedWorkloadProject) restoreImages(p plan.Project, s state.Project, specs []workloadMatrixSpec, cp campaignPause) error {
	if cp.Served < 0 || cp.Served > len(specs) || cp.Built < 0 || cp.Built > len(specs)-cp.Served || len(p.Images) != cp.Built || len(specs) == 0 {
		return fmt.Errorf("paused image count changed")
	}
	identities, err := concurrentImageIdentities(s, p.Images, true)
	if err != nil {
		return err
	}
	// A completed row can have a distinct model whose weights remain in storage.
	staged := slices.Clone(specs[:cp.Served])
	if cp.Reason == saveStage {
		if cp.Built+cp.Served >= len(specs) {
			return fmt.Errorf("invalid staged model boundary")
		}
		staged = append(staged, specs[cp.Served+cp.Built])
	}
	for _, spec := range staged {
		pin := campaignPin(spec)
		for _, m := range p.Models {
			if m.Resolved != nil && m.Resolved.Source.HFRepoID()+":"+m.Resolved.Source.HFRevision() == pin {
				c.models[pin] = m.ID
			}
		}
		if c.models[pin] == "" {
			return fmt.Errorf("missing staged model for completed row")
		}
	}
	for _, spec := range specs[cp.Served : cp.Served+cp.Built] {
		found := false
		for i, img := range p.Images {
			if img.Name != "qual-"+spec.Row.ID {
				continue
			}
			id := identities[i]
			if found || img.ID == "" || img.OnDeploy != "" || id.AMI == "" || len(id.SnapshotIDs) == 0 || img.ModelID == "" || img.Resolved == nil {
				return fmt.Errorf("invalid paused image identity")
			}
			found = true
			// Reuse the complete pin checks on a copy without scheduling a create.
			candidate := img
			candidate.OnDeploy = common.ActionCreate
			if err := validateWorkloadImage(spec, candidate); err != nil {
				return err
			}
			pin := campaignPin(spec)
			if previous := c.models[pin]; previous != "" && previous != img.ModelID {
				return fmt.Errorf("paused model changed")
			}
			c.models[pin] = img.ModelID
			c.ready[img.ID] = campaignImage{spec.Row.ID, img, id}
			c.cacheRepository = pullthrough.ECRRepositoryFromUpstream(c.project.ProjectID, img.Resolved.Runtime.UpstreamImageRef)
			c.runtimeDigest = spec.RuntimeDigest
		}
		if !found {
			return fmt.Errorf("missing paused row %s", spec.Row.ID)
		}
	}
	b, err := c.idleBaseline(p, s)
	if err != nil {
		return err
	}
	b.nat = cp.NAT
	c.baseline = b
	if cp.Served > 0 && cp.Built == 0 {
		if cp.CacheRepository == "" {
			return fmt.Errorf("missing runtime cache identity after final reset")
		}
		c.cacheRepository, c.runtimeDigest = cp.CacheRepository, specs[0].RuntimeDigest
	}
	return nil
}

func (c *sharedWorkloadProject) idleBaseline(p plan.Project, s state.Project) (campaignBaseline, error) {
	if err := c.verifyImages(p, s); err != nil {
		return campaignBaseline{}, err
	}
	p.Images, s.Images = nil, nil
	return inspectCampaignBaseline(p, s, c.models, c.baseline)
}

func (c *sharedWorkloadProject) checkReadAccess(ctx context.Context) (err error) {
	defer func() { c.budget.observeAccess(err) }()
	caller, err := c.query(ctx, "sts", "get-caller-identity", "--query", "[Account]")
	if err != nil {
		return err
	}
	if len(caller) != 1 || caller[0] != c.project.AccountID {
		return fmt.Errorf("cannot verify retained AWS account")
	}
	return nil
}

func (c *sharedWorkloadProject) verifyIdleInventory(ctx context.Context) error {
	if err := c.checkReadAccess(ctx); err != nil {
		return err
	}
	instances, err := queryConcurrentServiceActiveProjectInstances(ctx, c.runner, c.scope)
	if err != nil || instances != 0 {
		return fmt.Errorf("cannot prove all project workers and services are gone")
	}
	resources, err := queryLiveProjectTagInventory(ctx, c.runner, c.scope)
	if err != nil {
		return fmt.Errorf("cannot verify project resource tags")
	}
	for _, resource := range resources {
		switch resource.Component {
		case "service", "endpoint", "key":
			return fmt.Errorf("unexpected serving resources in idle project")
		}
	}
	tag := "Name=tag:" + awstags.KeyProjectID + ",Values=" + c.scope.ProjectID
	for _, args := range [][]string{
		{"ec2", "describe-volumes", "--filters", tag, "--query", "Volumes[].VolumeId"},
		{"ec2", "describe-launch-templates", "--filters", tag, "--query", "LaunchTemplates[].LaunchTemplateId"},
		{"autoscaling", "describe-auto-scaling-groups", "--filters", tag, "--query", "AutoScalingGroups[].AutoScalingGroupName"},
	} {
		items, err := c.query(ctx, args...)
		if err != nil || len(items) > 0 {
			return fmt.Errorf("cannot verify idle inventory with %s", args[1])
		}
	}
	return c.verifyArtifacts(ctx)
}

func (c *sharedWorkloadProject) verifyArtifacts(ctx context.Context) error {
	tag := "Name=tag:" + awstags.KeyProjectID + ",Values=" + c.scope.ProjectID
	images, err := c.query(ctx, "ec2", "describe-images", "--owners", "self", "--filters", tag, "--query", "Images[].ImageId")
	if err != nil || !c.matchArtifacts(images, false) {
		return fmt.Errorf("retained AMI inventory differs")
	}
	snapshots, err := c.query(ctx, "ec2", "describe-snapshots", "--owner-ids", "self", "--filters", tag, "--query", "Snapshots[].SnapshotId")
	if err != nil || !c.matchArtifacts(snapshots, true) {
		return fmt.Errorf("retained snapshot inventory differs")
	}
	for _, image := range c.ready {
		roots, err := c.query(ctx, "ec2", "describe-images", "--owners", "self", "--filters", tag, "Name=image-id,Values="+image.identity.AMI, "Name=state,Values=available", "--query", "Images[].BlockDeviceMappings[].Ebs.SnapshotId")
		if err != nil || !sameSnapshotSet(roots, image.identity.SnapshotIDs) {
			return fmt.Errorf("retained AMI unavailable or backing snapshots changed")
		}
	}
	return nil
}

func (c *sharedWorkloadProject) localSavepoint(dir, reason string) (*campaignPause, error) {
	before, err := campaignBinding(c.project, dir)
	if err != nil {
		return nil, err
	}
	p, s, err := c.read()
	if err != nil {
		return nil, err
	}
	if _, err := c.idleBaseline(p, s); err != nil {
		return nil, err
	}
	if c.baseline.nat == "" || c.generator != nil {
		return nil, fmt.Errorf("missing settled network or generator still attached")
	}
	binding, err := campaignBinding(c.project, dir)
	if err != nil || binding != before {
		return nil, fmt.Errorf("campaign changed while saving progress")
	}
	cp := &campaignPause{At: time.Now().UTC(), Reason: reason, Built: len(c.ready), Binding: binding, NAT: c.baseline.nat, CacheRepository: c.cacheRepository}
	for _, image := range c.ready {
		if worker := image.identity.WorkerInstance; worker != "" {
			if !workloadInstanceIDPattern.MatchString(worker) {
				return nil, fmt.Errorf("invalid build worker identity")
			}
			cp.Workers = append(cp.Workers, worker)
		}
	}
	slices.Sort(cp.Workers)
	return cp, nil
}

func (c *sharedWorkloadProject) checkpoint(ctx context.Context, dir, reason string) (*campaignPause, error) {
	cp, err := c.localSavepoint(dir, reason)
	if err != nil {
		return nil, err
	}
	if err := c.verifyIdleInventory(ctx); err != nil {
		return nil, err
	}
	binding, err := campaignBinding(c.project, dir)
	if err != nil || binding != cp.Binding {
		return nil, fmt.Errorf("campaign project files changed during idle verification")
	}
	return cp, nil
}

func sameSnapshotSet(a, b []string) bool {
	if len(a) == 0 {
		return false
	}
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func (c *sharedWorkloadProject) verifyResume(ctx context.Context, cp *campaignPause) error {
	if err := c.verifyIdleInventory(ctx); err != nil {
		return err
	}
	if err := c.verifyBaseline(ctx); err != nil {
		return err
	}
	if err := requireAppliedGVTQuota(ctx, c.runner, c.scope, c.ceiling); err != nil {
		return err
	}
	if len(cp.Workers) > 0 {
		for _, id := range cp.Workers {
			if !workloadInstanceIDPattern.MatchString(id) {
				return fmt.Errorf("invalid saved worker identity")
			}
		}
		states, err := c.query(ctx, "ec2", "describe-instances", "--filters", "Name=instance-id,Values="+strings.Join(cp.Workers, ","), "--query", "Reservations[].Instances[].State.Name")
		if err != nil || slices.ContainsFunc(states, func(s string) bool { return s != "terminated" }) {
			return fmt.Errorf("saved image workers may still be active")
		}
	}
	if cp.Built > 0 || cp.Served > 0 {
		if err := verifyWorkloadSidecar(ctx, c.runner, c.scope, c.repo, c.sidecarHash, c.h.t.TempDir()); err != nil {
			return err
		}
	}
	return nil
}
