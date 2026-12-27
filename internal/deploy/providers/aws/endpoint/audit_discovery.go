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

package endpoint

import (
	"context"
	"fmt"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
)

func (d *Deployer) discoverEndpointListenerRule(ctx context.Context) error {
	if d.state.ListenerRuleARN != "" {
		return nil
	}
	if d.state.ListenerARN == "" {
		return nil
	}

	elbv2Client, err := d.newELBV2ClientForRegion()
	if err != nil {
		return err
	}

	out, err := elbv2Client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{
		ListenerArn: aws.String(d.state.ListenerARN),
	})
	if err != nil {
		return fmt.Errorf("failed to describe listener rules for endpoint discovery: %w", err)
	}

	for _, rule := range out.Rules {
		if rule.RuleArn == nil || (rule.IsDefault != nil && *rule.IsDefault) {
			continue
		}
		arn := *rule.RuleArn
		tags, err := d.readELBV2Tags(ctx, elbv2Client, arn)
		if err != nil {
			return err
		}
		if hasRequiredEndpointTags(tags, d.provider.ProjectID(), d.endpoint.ID) {
			d.state.ListenerRuleARN = arn
			return nil
		}
	}

	return nil
}

func (d *Deployer) readELBV2Tags(ctx context.Context, elbv2Client listenerRuleAPI, resourceARN string) (map[string]string, error) {
	out, err := elbv2Client.DescribeTags(ctx, &elasticloadbalancingv2.DescribeTagsInput{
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

func hasRequiredEndpointTags(tags map[string]string, projectID, endpointID string) bool {
	return awstags.BelongsToDeployProject(tags, projectID) &&
		awstags.TagValue(tags, "component") == "endpoint" &&
		awstags.TagValue(tags, "endpoint_id") == endpointID
}
