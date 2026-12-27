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

package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"lvx-deploy/internal/deploy/deployment"
	"lvx-deploy/internal/staging/cloudwatch"
	"lvx-deploy/internal/types"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	elbtypes "github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
)

const (
	readyPollInterval        = 15 * time.Second
	readyPollTimeout         = deployment.ServiceBootstrapTimeout
	readyProgressLogInterval = 2 * time.Minute
)

// waitForReady polls ELBv2 DescribeTargetHealth until the deploy-owned capacity in
// the service Target Group reports a healthy state. A healthy target means the ALB
// has successfully hit the container's health check path and received a 2xx
// response, which confirms that the inference server is up and accepting requests.
//
// Services boot from a pre-built AMI; bootstrap is usually a few minutes. The
// 85-minute timeout is a ceiling for slow model/server startup.
func (d *Deployer) waitForReady(ctx context.Context) error {
	if d.state.TargetGroupARN == "" {
		return fmt.Errorf("target group ARN is not set; ensure the TG create step ran first")
	}

	elbv2Client, err := d.elbClient()
	if err != nil {
		return err
	}
	required := d.bootstrapRequiredCapacity()
	if required <= 0 {
		return fmt.Errorf("cannot wait for service readiness with required startup capacity %d", required)
	}
	exact := d.bootstrapRequiresExactPopulation()

	deadline := time.Now().Add(readyPollTimeout)
	lastProgressAt := time.Now()

	for {
		snapshot, err := describeTargetHealth(ctx, elbv2Client, d.state.TargetGroupARN)
		if err != nil {
			return fmt.Errorf("failed to describe target health while waiting for ready: %w", err)
		}
		if bootstrapPopulationReady(snapshot.healthy, snapshot.total, required, exact) {
			return nil
		}

		if time.Now().After(deadline) {
			msg := fmt.Sprintf(
				"timed out after %s waiting for inference server: %d/%d required instances healthy (%d registered); %s",
				readyPollTimeout,
				snapshot.healthy,
				required,
				snapshot.total,
				snapshot.summary,
			)
			return fmt.Errorf("%s", d.appendServiceLogLink(msg))
		}

		if time.Since(lastProgressAt) >= readyProgressLogInterval {
			elapsed := time.Since(deadline.Add(-readyPollTimeout)).Round(time.Second)
			message := fmt.Sprintf(
				"still starting inference server after %s: %d/%d required instances healthy (%d registered); %s",
				elapsed,
				snapshot.healthy,
				required,
				snapshot.total,
				snapshot.summary,
			)
			if progressErr := d.emitStepProgress(ctx, types.StepAWSServiceWaitReady, message); progressErr != nil {
				return progressErr
			}
			lastProgressAt = time.Now()
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(readyPollInterval):
		}
	}
}

type targetHealthSnapshot struct {
	healthy               int
	total                 int
	summary               string
	rawSummary            string
	instanceIDs           []string
	unusedCount           int
	unhealthyFailedChecks int
}

func describeTargetHealth(ctx context.Context, elbv2Client TargetHealthAPI, tgARN string) (targetHealthSnapshot, error) {
	out, err := elbv2Client.DescribeTargetHealth(ctx, &elasticloadbalancingv2.DescribeTargetHealthInput{
		TargetGroupArn: aws.String(tgARN),
	})
	if err != nil {
		return targetHealthSnapshot{}, err
	}

	descriptions := out.TargetHealthDescriptions
	return summarizeTargetHealthDescriptions(descriptions), nil
}

// summarizeTargetHealthDescriptions excludes draining predecessors from the
// bootstrap population. A target already draining cannot become the service's
// healthy replacement; counting it inflated desired totals and made a newly
// started watcher misclassify an intentional scale-down/restore overlap as an
// unhealthy ASG replacement.
func summarizeTargetHealthDescriptions(descriptions []elbtypes.TargetHealthDescription) targetHealthSnapshot {
	healthy := 0
	unused := 0
	failedChecks := 0
	draining := 0
	activeDescriptions := make([]elbtypes.TargetHealthDescription, 0, len(descriptions))
	instanceIDs := make([]string, 0, len(descriptions))
	for _, desc := range descriptions {
		if desc.TargetHealth != nil && desc.TargetHealth.State == elbtypes.TargetHealthStateEnumDraining {
			draining++
			continue
		}
		activeDescriptions = append(activeDescriptions, desc)
		if desc.Target != nil && desc.Target.Id != nil {
			if id := aws.ToString(desc.Target.Id); id != "" {
				instanceIDs = append(instanceIDs, id)
			}
		}
		if desc.TargetHealth == nil {
			continue
		}
		switch desc.TargetHealth.State {
		case elbtypes.TargetHealthStateEnumHealthy:
			healthy++
		case elbtypes.TargetHealthStateEnumUnused:
			unused++
		case elbtypes.TargetHealthStateEnumUnhealthy:
			if desc.TargetHealth.Reason == elbtypes.TargetHealthReasonEnumFailedHealthChecks {
				failedChecks++
			}
		}
	}

	friendly, raw := formatTargetHealthSummaries(activeDescriptions)
	if len(activeDescriptions) == 0 && draining > 0 {
		friendly = "previous target draining; waiting for replacement"
		_, raw = formatTargetHealthSummaries(descriptions)
	}

	return targetHealthSnapshot{
		healthy:               healthy,
		total:                 len(activeDescriptions),
		summary:               friendly,
		rawSummary:            raw,
		instanceIDs:           instanceIDs,
		unusedCount:           unused,
		unhealthyFailedChecks: failedChecks,
	}
}

func formatTargetHealthSummaries(descriptions []elbtypes.TargetHealthDescription) (friendly, raw string) {
	if len(descriptions) == 0 {
		return "no instances registered yet", "no instances registered yet"
	}

	friendlyParts := make([]string, 0, len(descriptions))
	rawParts := make([]string, 0, len(descriptions))
	for _, desc := range descriptions {
		f, r := formatTargetHealthEntry(desc)
		friendlyParts = append(friendlyParts, f)
		rawParts = append(rawParts, r)
	}
	return strings.Join(friendlyParts, ", "), strings.Join(rawParts, ", ")
}

func formatTargetHealthEntry(desc elbtypes.TargetHealthDescription) (friendly, raw string) {
	targetID := "unknown"
	if desc.Target != nil && desc.Target.Id != nil {
		targetID = aws.ToString(desc.Target.Id)
	}

	state := "unknown"
	reason := ""
	if desc.TargetHealth != nil {
		state = string(desc.TargetHealth.State)
		reason = strings.TrimSpace(string(desc.TargetHealth.Reason))
		if reason == "" {
			reason = strings.TrimSpace(aws.ToString(desc.TargetHealth.Description))
		}
	}

	raw = fmt.Sprintf("%s=%s", targetID, state)
	if reason != "" {
		raw += " (" + reason + ")"
	}

	friendly = fmt.Sprintf("instance %s: %s", targetID, targetHealthFriendlyLabel(state, reason))
	return friendly, raw
}

func targetHealthFriendlyLabel(state, reason string) string {
	switch state {
	case string(elbtypes.TargetHealthStateEnumInitial):
		if reason == string(elbtypes.TargetHealthReasonEnumRegistrationInProgress) {
			return "registering with load balancer"
		}
		return "starting"
	case string(elbtypes.TargetHealthStateEnumHealthy):
		return "passing health checks"
	case string(elbtypes.TargetHealthStateEnumUnused):
		if reason == string(elbtypes.TargetHealthReasonEnumNotInUse) {
			return "not routed by load balancer"
		}
		return "unused"
	case string(elbtypes.TargetHealthStateEnumUnhealthy):
		switch reason {
		case string(elbtypes.TargetHealthReasonEnumTimeout):
			return "health check timed out (still booting?)"
		case string(elbtypes.TargetHealthReasonEnumResponseCodeMismatch):
			return "health check returned non-2xx (inference not ready?)"
		case string(elbtypes.TargetHealthReasonEnumFailedHealthChecks):
			return "health checks pending"
		default:
			if reason != "" {
				return fmt.Sprintf("not ready (%s)", reason)
			}
			return "not ready"
		}
	case string(elbtypes.TargetHealthStateEnumDraining):
		return "draining"
	case string(elbtypes.TargetHealthStateEnumUnavailable):
		return "unavailable"
	default:
		if reason != "" {
			return fmt.Sprintf("%s (%s)", state, reason)
		}
		return state
	}
}

// formatTargetHealthSummary formats ELB target health for bootstrap progress logs.
func formatTargetHealthSummary(descriptions []elbtypes.TargetHealthDescription) string {
	friendly, _ := formatTargetHealthSummaries(descriptions)
	return friendly
}

// appendServiceLogLink adds a CloudWatch console deep link for the service log group.
func (d *Deployer) appendServiceLogLink(msg string) string {
	group := d.state.LogGroupName
	if group == "" {
		group = d.serviceLogGroupName()
	}
	region := d.serviceRegion()
	link := cloudwatch.LogGroupDeepLink(region, group)
	if link == "" {
		return msg
	}
	return msg + "\nCloudWatch logs: " + link
}
