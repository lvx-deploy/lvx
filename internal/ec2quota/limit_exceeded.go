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

package ec2quota

import (
	"errors"
	"fmt"
	"strings"

	"lvx-deploy/internal/awsapierr"
)

// IsVcpuLimitExceeded reports whether err is an EC2 VcpuLimitExceeded failure (API or embedded message).
func IsVcpuLimitExceeded(err error) bool {
	if err == nil {
		return false
	}
	if awsapierr.HasCode(err, "VcpuLimitExceeded") {
		return true
	}
	return strings.Contains(err.Error(), "VcpuLimitExceeded")
}

// LimitExceededMessage is operator-facing text when RunInstances rejects a launch for vCPU quota.
func LimitExceededMessage(region, instanceType string) string {
	region = strings.TrimSpace(region)
	instanceType = strings.TrimSpace(instanceType)

	var lines []string
	if fam, ok := FamilyFromInstanceType(instanceType); ok {
		lines = append(lines, fmt.Sprintf(
			"%s (%s) - AWS rejected this launch: On-Demand vCPU quota for %s is too low for %s.",
			fam.HeadlineName(), region, fam.QuotaName(), instanceType,
		))
		lines = append(lines, fmt.Sprintf(
			"Request a higher On-Demand vCPU quota for %s in %s. The new value applies only after AWS approves it. Then run lvx deploy again.",
			fam.QuotaName(), region,
		))
		if url := ConsoleURL(region, fam); url != "" {
			lines = append(lines, url)
		}
		return strings.Join(lines, "\n")
	}

	lines = append(lines, fmt.Sprintf(
		"AWS rejected this launch: On-Demand vCPU quota in %s is too low for %s.",
		region, instanceType,
	))
	lines = append(lines, fmt.Sprintf(
		"Request a higher On-Demand vCPU quota in %s. The new value applies only after AWS approves it. Then run lvx deploy again.",
		region,
	))
	if url := EC2ServiceQuotasHomeURL(region); url != "" {
		lines = append(lines, url)
	}
	return strings.Join(lines, "\n")
}

// BuildWorkerLaunchError formats an image-build worker launch failure without raw SDK noise.
func BuildWorkerLaunchError(imageID, region, instanceType string, err error) error {
	if IsVcpuLimitExceeded(err) {
		return fmt.Errorf("failed to launch build worker for %s: %s", imageID, LimitExceededMessage(region, instanceType))
	}
	return fmt.Errorf("failed to launch build worker for %s: %w", imageID, err)
}

// ServiceLaunchFailureError formats a service EC2 launch failure from quota exhaustion.
func ServiceLaunchFailureError(serviceID, region, instanceType string) error {
	return fmt.Errorf("failed to launch service %s: %s", strings.TrimSpace(serviceID), LimitExceededMessage(region, instanceType))
}

// RunInstancesFailureError maps a RunInstances error to operator text when appropriate.
func RunInstancesFailureError(region, instanceType string, err error) error {
	if IsVcpuLimitExceeded(err) {
		return errors.New(LimitExceededMessage(region, instanceType))
	}
	return fmt.Errorf("RunInstances failed: %w", err)
}
