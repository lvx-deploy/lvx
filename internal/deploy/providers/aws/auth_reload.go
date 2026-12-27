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

package aws

import (
	"context"
	_ "embed"
	"fmt"
	"strings"

	"lvx-deploy/internal/clioutput"
	deploypkg "lvx-deploy/internal/deploy"
	"lvx-deploy/internal/types/state"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

// authReloadShell reloads lvx-auth in-process via systemd (SIGHUP) when possible.
//
//go:embed scripts/auth_reload.sh
var authReloadShell string

// ssmSendAPI is the SSM surface used to push auth sidecar reloads.
type ssmSendAPI interface {
	SendCommand(ctx context.Context, params *ssm.SendCommandInput, optFns ...func(*ssm.Options)) (*ssm.SendCommandOutput, error)
}

// asgDescribeAPI is the Auto Scaling surface used to find service instance IDs.
type asgDescribeAPI interface {
	DescribeAutoScalingGroups(ctx context.Context, params *autoscaling.DescribeAutoScalingGroupsInput, optFns ...func(*autoscaling.Options)) (*autoscaling.DescribeAutoScalingGroupsOutput, error)
}

// ReloadServiceAuthSidecars best-effort signals lvx-auth on running service
// instances via SSM Run Command. Failures are logged and do not fail deploy -
// the sidecar poll loop remains the backup path.
func (p *Provider) ReloadServiceAuthSidecars(ctx context.Context, serviceIDs []string) error {
	if p == nil || len(serviceIDs) == 0 {
		return nil
	}
	region := p.Region()
	if region == "" {
		return nil
	}

	asgClient := p.autoscalingClient
	if asgClient == nil {
		asgClient = autoscaling.NewFromConfig(p.config, func(o *autoscaling.Options) {
			o.Region = region
		})
	}
	ssmClient := ssm.NewFromConfig(p.config, func(o *ssm.Options) {
		o.Region = region
	})

	return reloadServiceAuthSidecars(ctx, p, asgClient, ssmClient, serviceIDs)
}

type authReloadStateSource interface {
	serviceASGName(serviceID string) string
}

func (p *Provider) serviceASGName(serviceID string) string {
	if serviceID == "" || p.project == nil {
		return ""
	}
	var journal *state.AWSDeployJournal
	for _, svc := range p.project.Services {
		if svc.ID == serviceID {
			journal = svc.State.DeployJournal
			break
		}
	}
	return deploypkg.ServiceASGName(p.ProjectID(), serviceID, journal)
}

func reloadServiceAuthSidecars(
	ctx context.Context,
	src authReloadStateSource,
	asgClient asgDescribeAPI,
	ssmClient ssmSendAPI,
	serviceIDs []string,
) error {
	var instanceIDs []string
	seen := map[string]struct{}{}
	for _, serviceID := range serviceIDs {
		asgName := src.serviceASGName(serviceID)
		if asgName == "" || asgClient == nil {
			continue
		}
		ids, err := listASGInstanceIDs(ctx, asgClient, asgName)
		if err != nil {
			clioutput.WarnNotice(ctx, "auth sidecar reload: list instances for %s: %v", serviceID, err)
			continue
		}
		for _, id := range ids {
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			instanceIDs = append(instanceIDs, id)
		}
	}
	if len(instanceIDs) == 0 || ssmClient == nil {
		return nil
	}

	_, err := ssmClient.SendCommand(ctx, &ssm.SendCommandInput{
		DocumentName: awssdk.String("AWS-RunShellScript"),
		InstanceIds:  instanceIDs,
		Parameters: map[string][]string{
			"commands": {authReloadShell},
		},
		Comment: awssdk.String("lvx-auth allowlist reload after auth manifest sync"),
	})
	if err != nil {
		return fmt.Errorf("ssm SendCommand for lvx-auth reload: %w", err)
	}
	return nil
}

func listASGInstanceIDs(ctx context.Context, asgClient asgDescribeAPI, asgName string) ([]string, error) {
	out, err := asgClient.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
		AutoScalingGroupNames: []string{asgName},
	})
	if err != nil {
		return nil, err
	}
	if len(out.AutoScalingGroups) == 0 {
		return nil, nil
	}
	var ids []string
	for _, inst := range out.AutoScalingGroups[0].Instances {
		id := awssdk.ToString(inst.InstanceId)
		if id == "" {
			continue
		}
		// Skip instances that are terminating.
		life := string(inst.LifecycleState)
		if strings.Contains(strings.ToLower(life), "terminat") {
			continue
		}
		ids = append(ids, id)
	}
	return ids, nil
}
