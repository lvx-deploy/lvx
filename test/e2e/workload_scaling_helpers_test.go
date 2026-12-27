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
	"time"

	"lvx-deploy/internal/awsregion"
	"lvx-deploy/internal/types/common"
)

// waitWorkloadCapacity requires the ASG's actual desired/min/max and lifecycle
// state to match; a CLI success message alone is not scaling evidence.
func waitWorkloadCapacity(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope, asg string, expected int, interval time.Duration) error {
	if _, ok := ctx.Deadline(); !ok {
		return fmt.Errorf("capacity observation requires a deadline")
	}
	if runner == nil || !liveASGNamePattern.MatchString(asg) || awsregion.Validate(scope.Region) != nil || !liveAWSProfilePattern.MatchString(scope.Profile) || expected < 0 || expected > 2 || interval <= 0 {
		return fmt.Errorf("invalid bounded capacity observation")
	}
	for {
		out, err := runner.Run(ctx, "aws", "autoscaling", "describe-auto-scaling-groups", "--auto-scaling-group-names", asg, "--region", scope.Region, "--profile", scope.Profile, "--output", "json", "--no-cli-pager")
		if err != nil {
			return fmt.Errorf("could not inspect service capacity")
		}
		var response struct {
			Groups []struct {
				Min       *int `json:"MinSize"`
				Max       *int `json:"MaxSize"`
				Desired   *int `json:"DesiredCapacity"`
				Instances []struct {
					LifecycleState string `json:"LifecycleState"`
					HealthStatus   string `json:"HealthStatus"`
				} `json:"Instances"`
			} `json:"AutoScalingGroups"`
		}
		if json.Unmarshal(out, &response) != nil || len(response.Groups) != 1 {
			return fmt.Errorf("service capacity inventory was incomplete")
		}
		group := response.Groups[0]
		if group.Min == nil || group.Max == nil || group.Desired == nil || group.Instances == nil {
			return fmt.Errorf("service capacity inventory was incomplete")
		}
		ready := *group.Min == expected && *group.Max == expected && *group.Desired == expected && len(group.Instances) == expected
		for _, instance := range group.Instances {
			ready = ready && instance.LifecycleState == "InService" && instance.HealthStatus == "Healthy"
		}
		if ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

// runWorkloadScaleZeroRestore is a disruptive step. On any error the caller
// must stop dependent checks and run project cleanup instead of adding capacity.
func runWorkloadScaleZeroRestore(ctx context.Context, h *TestHelper, runner liveProcessRunner, scope liveInventoryScope, identity concurrentServiceIdentity, beforeRestore func(context.Context) error) error {
	if err := validateLiveComponentID(common.ComponentKindService, identity.ServiceID); err != nil || beforeRestore == nil {
		return fmt.Errorf("scale probe requires an approved service")
	}
	for _, target := range []string{"0", "1"} {
		if target == "1" {
			if err := beforeRestore(ctx); err != nil {
				return fmt.Errorf("capacity or budget check blocked service restoration")
			}
		}
		edit := h.RunLiveContext(ctx, "service", "edit", identity.ServiceID, "--min-instances", target, "--max-instances", target, "--yes")
		if edit.ExitCode != 0 {
			return fmt.Errorf("could not plan service capacity %s", target)
		}
		deploy := h.RunLiveContextAttached(ctx, "deploy", "--yes", "--wait-services")
		if deploy.ExitCode != 0 {
			return fmt.Errorf("could not deploy service capacity %s", target)
		}
		expected := 0
		if target == "1" {
			expected = 1
		}
		if err := waitWorkloadCapacity(ctx, runner, scope, identity.ASGName, expected, 10*time.Second); err != nil {
			return err
		}
	}
	return nil
}
