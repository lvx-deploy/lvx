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
	"github.com/aws/aws-sdk-go-v2/service/ec2"

	"github.com/aws/aws-sdk-go-v2/service/autoscaling"

	"fmt"
	"lvx-deploy/internal/orphan"

	"context"
	"lvx-deploy/internal/defaults"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
)

func (s *Scanner) scanServiceAutoScalingGroups(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.asg.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
		Filters: []asgtypes.Filter{
			{Name: aws.String(awstags.TagFilterName("managed")), Values: []string{"true"}},
			{Name: aws.String(awstags.TagFilterName("project_id")), Values: []string{s.projectID}},
			{Name: aws.String(awstags.TagFilterName("component")), Values: []string{"service"}},
		},
	})
	if err != nil {
		return nil, 0, fmt.Errorf("listing tagged auto scaling groups: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, asg := range out.AutoScalingGroups {
		resourceID := aws.ToString(asg.AutoScalingGroupName)
		if resourceID == "" {
			continue
		}
		tagMap := toASGTagMap(asg.Tags)
		if awstags.TagValue(tagMap, "component") != "service" {
			continue
		}
		scanned++
		record, ok := s.orphanServiceRecord("auto_scaling_group", resourceID, tagMap, deletionOrderServiceAutoScalingGroup)
		if ok {
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) scanServiceSecurityGroups(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.ec2.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{Filters: s.serviceBaseFilters()})
	if err != nil {
		return nil, 0, fmt.Errorf("listing tagged service security groups: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, sg := range out.SecurityGroups {
		resourceID := aws.ToString(sg.GroupId)
		if resourceID == "" {
			continue
		}
		tagMap := toTagMap(sg.Tags)
		// Guard against test fakes that ignore API filters.
		if awstags.TagValue(tagMap, "component") != "service" {
			continue
		}
		scanned++
		record, ok := s.orphanServiceRecord("security_group", resourceID, tagMap, deletionOrderServiceSecurityGroup)
		if ok {
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) scanServiceLaunchTemplates(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.ec2.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{Filters: s.serviceBaseFilters()})
	if err != nil {
		return nil, 0, fmt.Errorf("listing tagged service launch templates: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	for _, lt := range out.LaunchTemplates {
		resourceID := aws.ToString(lt.LaunchTemplateId)
		if resourceID == "" {
			continue
		}
		tagMap := toTagMap(lt.Tags)
		// Guard against test fakes that ignore API filters.
		if awstags.TagValue(tagMap, "component") != "service" {
			continue
		}
		scanned++
		record, ok := s.orphanServiceRecord("launch_template", resourceID, tagMap, deletionOrderServiceLaunchTemplate)
		if ok {
			if name := aws.ToString(lt.LaunchTemplateName); name != "" {
				record.Name = name
			}
			records = append(records, record)
		}
	}

	return records, scanned, nil
}

func (s *Scanner) orphanServiceRecord(resourceType string, resourceID string, tagMap map[string]string, deletionOrder int) (orphan.Record, bool) {
	serviceID := strings.TrimSpace(awstags.TagValue(tagMap, "service_id"))
	reason, orphaned := serviceOrphanReason(serviceID, s.serviceIDs)
	if !orphaned {
		return orphan.Record{}, false
	}

	return orphan.Record{
		Provider:      "aws",
		Region:        s.region,
		Service:       "ec2",
		ResourceType:  resourceType,
		ResourceID:    resourceID,
		Name:          strings.TrimSpace(tagMap["Name"]),
		ComponentID:   serviceID,
		Reason:        reason,
		DeletionOrder: deletionOrder,
		Tags:          tagMap,
	}, true
}

// scanEphemeralInstances finds staging worker EC2 instances tagged with
// lvx-deploy:lifecycle=ephemeral that are orphaned. A worker is considered orphaned when:
//   - Its lvx-deploy:service_id tag is missing or does not correspond to a known service, OR
//   - Its service IS known but the instance has been running longer than the maximum
//     staging window (defaults.StagingWorkerMaxWait), indicating a stuck worker.
//
// Instances that are already terminated or shutting-down are excluded.
func (s *Scanner) scanEphemeralInstances(ctx context.Context) ([]orphan.Record, int, error) {
	out, err := s.ec2.DescribeInstances(ctx, &ec2.DescribeInstancesInput{
		Filters: []ec2types.Filter{
			{Name: aws.String(awstags.TagFilterName("managed")), Values: []string{"true"}},
			{Name: aws.String(awstags.TagFilterName("project_id")), Values: []string{s.projectID}},
			{Name: aws.String(awstags.TagFilterName("lifecycle")), Values: []string{"ephemeral"}},
			// Only inspect instances that are still consuming resources.
			{Name: aws.String("instance-state-name"), Values: []string{"pending", "running", "stopping", "stopped"}},
		},
	})
	if err != nil {
		return nil, 0, fmt.Errorf("listing ephemeral EC2 instances: %w", err)
	}

	records := make([]orphan.Record, 0)
	scanned := 0
	now := time.Now()

	for _, reservation := range out.Reservations {
		for _, inst := range reservation.Instances {
			instanceID := aws.ToString(inst.InstanceId)
			if instanceID == "" {
				continue
			}
			tagMap := toTagMap(inst.Tags)
			if !s.hasManagedTags(tagMap) {
				continue
			}
			scanned++

			serviceID := strings.TrimSpace(awstags.TagValue(tagMap, "service_id"))
			_, knownService := s.serviceIDs[serviceID]

			var reason orphan.Reason
			switch {
			case serviceID == "":
				reason = orphan.ReasonMissingServiceIDTag
			case !knownService:
				reason = orphan.ReasonServiceIDNotInState
			case inst.LaunchTime != nil && now.Sub(*inst.LaunchTime) > defaults.EC2TempWorkerMaxWait:
				// Service is in state but the worker has exceeded the max staging window.
				reason = orphan.ReasonEphemeralWorkerTimeout
			default:
				// Actively staging - not orphaned.
				continue
			}

			records = append(records, orphan.Record{
				Provider:      "aws",
				Region:        s.region,
				Service:       "ec2",
				ResourceType:  "ephemeral_instance",
				ResourceID:    instanceID,
				Name:          strings.TrimSpace(tagMap["Name"]),
				ComponentID:   serviceID,
				Reason:        reason,
				DeletionOrder: deletionOrderEphemeralInstance,
				Tags:          tagMap,
			})
		}
	}

	return records, scanned, nil
}

func serviceOrphanReason(serviceID string, knownServices map[string]struct{}) (orphan.Reason, bool) {
	if serviceID == "" {
		return orphan.ReasonMissingServiceIDTag, true
	}

	if _, exists := knownServices[serviceID]; !exists {
		return orphan.ReasonServiceIDNotInState, true
	}

	return "", false
}

func (s *Scanner) serviceBaseFilters() []ec2types.Filter {
	return []ec2types.Filter{
		{Name: aws.String(awstags.TagFilterName("managed")), Values: []string{"true"}},
		{Name: aws.String(awstags.TagFilterName("project_id")), Values: []string{s.projectID}},
		{Name: aws.String(awstags.TagFilterName("component")), Values: []string{"service"}},
	}
}
