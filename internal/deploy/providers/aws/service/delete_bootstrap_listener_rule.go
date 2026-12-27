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

	"lvx-deploy/internal/awsapierr"
	deploymeta "lvx-deploy/internal/deploy/deployment"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
)

// deleteBootstrapListenerRule removes the ephemeral bootstrap ALB listener rule.
// Idempotent: missing ARN or already-deleted rules succeed.
func (d *Deployer) deleteBootstrapListenerRule(ctx context.Context) error {
	elbv2Client, err := d.elbClient()
	if err != nil {
		return err
	}

	if d.state.BootstrapListenerRuleARN == "" {
		if err := d.discoverBootstrapListenerRule(ctx, elbv2Client); err != nil {
			return err
		}
	}
	if d.state.BootstrapListenerRuleARN == "" {
		return nil
	}

	_, err = elbv2Client.DeleteRule(ctx, &elasticloadbalancingv2.DeleteRuleInput{
		RuleArn: aws.String(d.state.BootstrapListenerRuleARN),
	})
	if err != nil {
		if awsapierr.NotFound(err) {
			d.state.BootstrapListenerRuleARN = ""
			d.state.BootstrapListenerRulePath = ""
			return nil
		}
		return fmt.Errorf("failed to delete temporary listener rule: %w", err)
	}

	d.state.BootstrapListenerRuleARN = ""
	d.state.BootstrapListenerRulePath = ""
	return nil
}

// DeleteBootstrapListenerRule removes the ephemeral bootstrap ALB listener rule
// without deleting the rest of the service. Used when an endpoint takes over routing.
func (d *Deployer) DeleteBootstrapListenerRule(ctx context.Context, network *deploymeta.NetworkDeployment) error {
	if network != nil {
		if network.Region != "" {
			d.state.Region = network.Region
		}
		if network.ListenerARN != "" {
			d.state.ListenerARN = network.ListenerARN
		}
	}
	d.hydrateServiceStateFromJournal(d.service.State)
	return d.deleteBootstrapListenerRule(ctx)
}

// discoverBootstrapListenerRule finds a service-tagged bootstrap listener rule
// on the shared HTTP listener when the journal ARN is unset.
func (d *Deployer) discoverBootstrapListenerRule(ctx context.Context, elbv2Client bootstrapListenerRuleDiscoverAPI) error {
	if d.state.BootstrapListenerRuleARN != "" {
		return nil
	}
	if d.state.ListenerARN == "" {
		return nil
	}

	out, err := elbv2Client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{
		ListenerArn: aws.String(d.state.ListenerARN),
	})
	if err != nil {
		// The listener may already be gone after a partial network teardown. In
		// that case there cannot be a bootstrap rule left to discover.
		if awsapierr.NotFound(err) {
			return nil
		}
		return fmt.Errorf("failed to describe listener rules for temporary rule discovery: %w", err)
	}

	for _, rule := range out.Rules {
		if rule.RuleArn == nil || (rule.IsDefault != nil && *rule.IsDefault) {
			continue
		}
		arn := *rule.RuleArn
		tags, err := readBootstrapListenerRuleTags(ctx, elbv2Client, arn)
		if err != nil {
			return err
		}
		if !hasRequiredServiceTags(tags, d.provider.ProjectID(), d.service.ID) {
			continue
		}
		if awstags.TagValue(tags, "resource") != "bootstrap_listener_rule" {
			continue
		}
		d.state.BootstrapListenerRuleARN = arn
		return nil
	}
	return nil
}

func readBootstrapListenerRuleTags(ctx context.Context, client bootstrapListenerRuleDiscoverAPI, resourceARN string) (map[string]string, error) {
	out, err := client.DescribeTags(ctx, &elasticloadbalancingv2.DescribeTagsInput{
		ResourceArns: []string{resourceARN},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to describe tags for %s: %w", resourceARN, err)
	}
	tags := map[string]string{}
	for _, desc := range out.TagDescriptions {
		for _, tag := range desc.Tags {
			if tag.Key != nil && tag.Value != nil {
				tags[*tag.Key] = *tag.Value
			}
		}
	}
	return tags, nil
}
