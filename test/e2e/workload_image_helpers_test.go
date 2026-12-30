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
	"regexp"
	"strings"
	"time"

	"lvx-deploy/internal/awsregion"
	"lvx-deploy/internal/repository"
	"lvx-deploy/internal/types/plan"
	"lvx-deploy/internal/types/state"
)

// runWorkloadImageBuild is called only after project ownership, preflight,
// budget and cleanup are established by the scenario. It never prints raw CLI
// output. The caller is responsible for verifying that the worker terminated.
func runWorkloadImageBuild(ctx context.Context, h *TestHelper, repo *repository.ProjectRepository, image plan.Image, exerciseDetach bool) (concurrentImageIdentity, error) {
	ids, err := runWorkloadImageBatch(ctx, h, repo, []plan.Image{image}, exerciseDetach, nil, "")
	if err != nil {
		return concurrentImageIdentity{}, err
	}
	return ids[0], nil
}

func runWorkloadImageBatch(ctx context.Context, h *TestHelper, repo *repository.ProjectRepository, images []plan.Image, exerciseDetach bool, shared *sharedWorkloadProject, row string) ([]concurrentImageIdentity, error) {
	return watchWorkloadImages(ctx, h, repo, images, exerciseDetach, shared, row, false)
}

func watchWorkloadImages(ctx context.Context, h *TestHelper, repo *repository.ProjectRepository, images []plan.Image, exerciseDetach bool, shared *sharedWorkloadProject, row string, detachOnly bool) ([]concurrentImageIdentity, error) {
	if len(images) < 1 || len(images) > 2 {
		return nil, fmt.Errorf("invalid build batch size")
	}
	var detached []concurrentImageIdentity
	if exerciseDetach {
		markers := []string{"[✓] 1/12 Booting image build worker"}
		if len(images) > 1 {
			markers = nil
			for _, image := range images {
				markers = append(markers, fmt.Sprintf("[✓] %s (%s): 1/12 Booting image build worker", image.Name, image.ID))
			}
		}
		var watch *campaignActive
		if shared != nil {
			watch = shared.active
			if watch != nil && watch.ServiceHash != "" {
				watch = watch.Prefetch
			}
		}
		if watch == nil {
			if shared != nil {
				for _, im := range images {
					if err := recoveryEvent(shared.dir, "image submission "+im.Name, "RUNNING"); err != nil {
						return nil, err
					}
				}
			}
			first := h.RunLiveContextDetachAfter(ctx, markers, "deploy", "--yes")
			if first.ExitCode != 0 || !strings.Contains(first.Output, "resume in-flight deployment watch") || strings.Contains(first.Output, "Image build complete") || strings.Contains(first.Output, "Deployment complete") {
				writeWorkloadCommandDiagnostic("image-detach-output.txt", first.Output)
				if current, err := repo.ReadState(); err == nil {
					if shared != nil {
						for _, im := range images {
							outcome := "unverified"
							for _, item := range current.Images {
								if item.ID != im.ID {
									continue
								}
								if item.Build.Worker != nil && item.Build.Worker.InstanceID != "" {
									outcome = "launched"
								} else if workloadImageCapacityBlocked(current, im.ModelID) {
									outcome = "capacity rejected"
								}
							}
							if err := recoveryEvent(shared.dir, "image "+im.Name+" "+outcome, "BLOCKED"); err != nil {
								return nil, err
							}
						}
					}
					for _, image := range images {
						if workloadImageCapacityBlocked(current, image.ModelID) {
							if shared != nil && ctx.Err() == nil && capacityLaunchFailure(first) {
								return nil, errWorkerCapacity
							}
							return nil, fmt.Errorf("image worker blocked by insufficient EC2 capacity")
						}
					}
				}
				return nil, fmt.Errorf("image build detach assertions failed (exit=%d, resume_hint=%t, image_complete=%t, deploy_complete=%t)", first.ExitCode, strings.Contains(first.Output, "resume in-flight deployment watch"), strings.Contains(first.Output, "Image build complete"), strings.Contains(first.Output, "Deployment complete"))
			}
			beforeState, err := repo.ReadState()
			if err != nil {
				return nil, fmt.Errorf("read detached image state")
			}
			before, err := concurrentImageIdentities(beforeState, images, false)
			if err != nil || len(before) != len(images) || before[0].TaskID == "" || before[0].WorkerInstance == "" || before[0].LogGroup == "" || before[0].LogStream == "" {
				return nil, fmt.Errorf("detached image did not retain its worker and task identity")
			}
			if len(before) > 1 {
				if err := validateDistinctConcurrentImageIdentities(before, false); err != nil {
					return nil, err
				}
			}
			watch = &campaignActive{Row: row, Started: time.Now().UTC(), Build: before}
			if shared != nil {
				if err := shared.saveWorker(watch); err != nil {
					return nil, err
				}
				for _, im := range images {
					if err := recoveryEvent(shared.dir, "image submission "+im.Name, "RECORDED"); err != nil {
						return nil, err
					}
				}
			}
		}
		detached = watch.Build
		if !watch.ResumeChecked {
			checkpoint := h.RunLiveContextDetachAfter(ctx, markers, "deploy", "--yes")
			if checkpoint.ExitCode != 0 || !strings.Contains(checkpoint.Output, "Resuming In-flight Deployment Watch") || strings.Contains(checkpoint.Output, "Are you sure you want to proceed with deploying these changes?") {
				if shared != nil && shared.holdActive && campaignSSOFailure(checkpoint) {
					return nil, errActiveExpired
				}
				return nil, fmt.Errorf("image build resume did not meet the watch assertions")
			}
			afterState, err := repo.ReadState()
			if err != nil {
				return nil, fmt.Errorf("read resumed image state")
			}
			after, err := concurrentImageIdentities(afterState, images, false)
			if err != nil || requireStableConcurrentImageIdentities(detached, after) != nil {
				return nil, fmt.Errorf("image task or worker changed during resume")
			}
			if shared != nil {
				next := *watch
				next.ResumeChecked = true
				if err := shared.saveWorker(&next); err != nil {
					return nil, err
				}
			}
		}
	}
	if detachOnly {
		if shared == nil || shared.active == nil || shared.active.Prefetch == nil || !shared.active.Prefetch.ResumeChecked {
			return nil, fmt.Errorf("missing detached worker checkpoint")
		}
		return detached, nil
	}
	result := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
	if result.ExitCode != 0 {
		if shared != nil && shared.holdActive && campaignSSOFailure(result) {
			return nil, errActiveExpired
		}
		return nil, fmt.Errorf("image deployment failed with exit code %d", result.ExitCode)
	}
	if exerciseDetach && !strings.Contains(result.Output, "Resuming In-flight Deployment Watch") {
		return nil, fmt.Errorf("image deployment did not resume the existing task")
	}
	settled, err := repo.ReadState()
	if err != nil {
		return nil, fmt.Errorf("read settled image state")
	}
	identities, err := concurrentImageIdentities(settled, images, true)
	if err != nil || len(identities) != len(images) || identities[0].AMI == "" || len(identities[0].SnapshotIDs) == 0 {
		return nil, fmt.Errorf("image did not settle with an AMI and snapshot")
	}
	if len(images) > 1 {
		if err := validateDistinctConcurrentImageIdentities(identities, true); err != nil {
			return nil, err
		}
	}
	for i, worker := range detached {
		id := &identities[i]
		if worker.ImageID != id.ImageID {
			return nil, fmt.Errorf("settled build identity changed")
		}
		id.TaskID, id.WorkerInstance, id.LogGroup, id.LogStream = worker.TaskID, worker.WorkerInstance, worker.LogGroup, worker.LogStream
	}
	return identities, nil
}

func workloadImageCapacityBlocked(project state.Project, modelID string) bool {
	if modelID == "" {
		return false
	}
	for _, model := range project.Models {
		if model.ID == modelID && model.Staging.Error != nil && strings.Contains(model.Staging.Error.Message, "InsufficientInstanceCapacity") {
			return true
		}
	}
	for _, image := range project.Images {
		if image.ModelID == modelID && image.Build.Error != nil && strings.Contains(image.Build.Error.Message, "InsufficientInstanceCapacity") {
			return true
		}
	}
	return false
}

var workloadInstanceIDPattern = regexp.MustCompile(`^i-([0-9a-f]{8}|[0-9a-f]{17})$`)

// waitForWorkloadWorkerTermination prevents a later fleet launch from
// overlapping an image worker under the regional vCPU ceiling.
func waitForWorkloadWorkerTermination(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, instanceID string, interval time.Duration) error {
	if _, ok := ctx.Deadline(); !ok {
		return fmt.Errorf("worker termination check requires a deadline")
	}
	if runner == nil || !workloadInstanceIDPattern.MatchString(instanceID) || awsregion.Validate(scope.Region) != nil || !liveAWSProfilePattern.MatchString(scope.Profile) || interval <= 0 {
		return fmt.Errorf("worker termination check requires a valid instance, scope and polling interval")
	}
	for {
		out, err := runner.Run(ctx, "aws", "ec2", "describe-instances", "--instance-ids", instanceID, "--query", "Reservations[].Instances[].State.Name", "--region", scope.Region, "--profile", scope.Profile, "--output", "json", "--no-cli-pager")
		if err != nil {
			if expiredAWSRead(err) {
				return fmt.Errorf("image worker termination: %w", errReadExpired)
			}
			return fmt.Errorf("could not verify image worker termination")
		}
		var states []string
		if json.Unmarshal(out, &states) != nil || len(states) != 1 {
			return fmt.Errorf("worker termination inventory was incomplete")
		}
		if states[0] == "terminated" {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}
