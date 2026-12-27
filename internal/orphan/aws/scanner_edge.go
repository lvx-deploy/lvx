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
	"fmt"
	"lvx-deploy/internal/orphan"

	"context"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
)

func (s *Scanner) scanLoadBalancers(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.elbv2.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{})
	if err != nil {
		return nil, 0, fmt.Errorf("listing load balancers: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, lb := range out.LoadBalancers {
		arn := aws.ToString(lb.LoadBalancerArn)
		if arn == "" {
			continue
		}
		scanned++

		tagMap, err := s.readELBv2Tags(ctx, arn)
		if err != nil {
			return nil, scanned, err
		}
		if !s.hasManagedTags(tagMap) {
			continue
		}

		name := aws.ToString(lb.LoadBalancerName)
		record, ok := s.orphanRecord("load_balancer", arn, tagMap, deletionOrderLoadBalancer)
		if ok {
			if name != "" {
				record.Name = name
			}
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) scanListeners(ctx context.Context) ([]orphan.Record, int, error) {
	lbOut, err := s.elbv2.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{})
	if err != nil {
		return nil, 0, fmt.Errorf("listing load balancers for listener scan: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, lb := range lbOut.LoadBalancers {
		lbARN := aws.ToString(lb.LoadBalancerArn)
		if lbARN == "" {
			continue
		}

		listenerOut, err := s.elbv2.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{LoadBalancerArn: aws.String(lbARN)})
		if err != nil {
			return nil, scanned, fmt.Errorf("listing listeners for %s: %w", lbARN, err)
		}

		for _, listener := range listenerOut.Listeners {
			arn := aws.ToString(listener.ListenerArn)
			if arn == "" {
				continue
			}
			scanned++

			tagMap, err := s.readELBv2Tags(ctx, arn)
			if err != nil {
				return nil, scanned, err
			}
			if !s.hasManagedTags(tagMap) {
				continue
			}

			record, ok := s.orphanRecord("listener", arn, tagMap, deletionOrderListener)
			if ok {
				records = append(records, record)
			}
		}
	}

	return records, scanned, nil
}

// scanServiceListenerRules finds ALB listener rules tagged as endpoint resources or
// service bootstrap rules whose component ID is missing or not present in state.
// Default listener rules are skipped.
func (s *Scanner) scanServiceListenerRules(ctx context.Context) ([]orphan.Record, int, error) {
	lbOut, err := s.elbv2.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{})
	if err != nil {
		return nil, 0, fmt.Errorf("listing load balancers for listener rule scan: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, lb := range lbOut.LoadBalancers {
		lbARN := aws.ToString(lb.LoadBalancerArn)
		if lbARN == "" {
			continue
		}

		listenerOut, err := s.elbv2.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{
			LoadBalancerArn: aws.String(lbARN),
		})
		if err != nil {
			return nil, scanned, fmt.Errorf("listing listeners for %s: %w", lbARN, err)
		}

		for _, listener := range listenerOut.Listeners {
			listenerARN := aws.ToString(listener.ListenerArn)
			if listenerARN == "" {
				continue
			}

			rulesOut, err := s.elbv2.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{
				ListenerArn: aws.String(listenerARN),
			})
			if err != nil {
				return nil, scanned, fmt.Errorf("listing rules for listener %s: %w", listenerARN, err)
			}

			for _, rule := range rulesOut.Rules {
				arn := aws.ToString(rule.RuleArn)
				if arn == "" || (rule.IsDefault != nil && *rule.IsDefault) {
					continue
				}
				scanned++

				tagMap, err := s.readELBv2Tags(ctx, arn)
				if err != nil {
					return nil, scanned, err
				}
				if !s.hasManagedTags(tagMap) {
					continue
				}

				switch awstags.TagValue(tagMap, "component") {
				case "endpoint":
					record, ok := s.orphanEndpointRecord("listener_rule", arn, tagMap, deletionOrderEndpointListenerRule)
					if ok {
						record.Service = "elbv2"
						records = append(records, record)
					}
				case "service":
					if awstags.TagValue(tagMap, "resource") != "bootstrap_listener_rule" {
						continue
					}
					record, ok := s.orphanServiceRecord("listener_rule", arn, tagMap, deletionOrderServiceListenerRule)
					if ok {
						record.Service = "elbv2"
						records = append(records, record)
					}
				}
			}
		}
	}

	return records, scanned, nil
}

func (s *Scanner) scanTargetGroups(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.elbv2.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{})
	if err != nil {
		return nil, 0, fmt.Errorf("listing target groups: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, tg := range out.TargetGroups {
		arn := aws.ToString(tg.TargetGroupArn)
		if arn == "" {
			continue
		}
		scanned++

		tagMap, err := s.readELBv2Tags(ctx, arn)
		if err != nil {
			return nil, scanned, err
		}
		if !s.hasManagedTags(tagMap) {
			continue
		}

		name := aws.ToString(tg.TargetGroupName)
		var record orphan.Record
		var ok bool
		if awstags.TagValue(tagMap, "component") == "service" {
			record, ok = s.orphanServiceRecord("target_group", arn, tagMap, deletionOrderServiceTargetGroup)
		} else {
			record, ok = s.orphanRecord("target_group", arn, tagMap, deletionOrderTargetGroup)
		}
		if ok {
			if name != "" {
				record.Name = name
			}
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) readELBv2Tags(ctx context.Context, arn string) (map[string]string, error) {
	out, err := s.elbv2.DescribeTags(ctx, &elasticloadbalancingv2.DescribeTagsInput{ResourceArns: []string{arn}})
	if err != nil {
		return nil, fmt.Errorf("reading ELBv2 tags for %s: %w", arn, err)
	}
	if len(out.TagDescriptions) == 0 {
		return map[string]string{}, nil
	}
	return toELBv2TagMap(out.TagDescriptions[0].Tags), nil
}

func (s *Scanner) orphanEndpointRecord(resourceType string, resourceID string, tagMap map[string]string, deletionOrder int) (orphan.Record, bool) {
	endpointID := strings.TrimSpace(awstags.TagValue(tagMap, "endpoint_id"))
	reason, orphaned := endpointOrphanReason(endpointID, s.endpointIDs)
	if !orphaned {
		return orphan.Record{}, false
	}

	return orphan.Record{
		Provider:      "aws",
		Region:        s.region,
		Service:       "elbv2",
		ResourceType:  resourceType,
		ResourceID:    resourceID,
		Name:          strings.TrimSpace(tagMap["Name"]),
		ComponentID:   endpointID,
		Reason:        reason,
		DeletionOrder: deletionOrder,
		Tags:          tagMap,
	}, true
}

func endpointOrphanReason(endpointID string, knownEndpoints map[string]struct{}) (orphan.Reason, bool) {
	if endpointID == "" {
		return orphan.ReasonMissingEndpointIDTag, true
	}
	if _, exists := knownEndpoints[endpointID]; !exists {
		return orphan.ReasonEndpointIDNotInState, true
	}
	return "", false
}
