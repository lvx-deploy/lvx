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
	"fmt"
	"strings"

	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/orphan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	asgtypes "github.com/aws/aws-sdk-go-v2/service/autoscaling/types"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

// deletionOrderDockerHubSecret is intentionally 0 - secrets have no downstream dependencies.
const deletionOrderDockerHubSecret = 0

// deletionOrderHuggingFaceSecret is intentionally 0 - secrets have no downstream dependencies.
const deletionOrderHuggingFaceSecret = 0

const deletionOrderKeySecret = 0

func (s *Scanner) prepareServiceRoleCandidates(ctx context.Context) error {
	if s.serviceRoleCandidates == nil {
		s.serviceRoleCandidates = make(map[string]struct{})
	}
	for serviceID := range s.serviceIDs {
		s.serviceRoleCandidates[serviceID] = struct{}{}
	}
	if s.asg == nil {
		return nil
	}

	out, err := s.asg.DescribeAutoScalingGroups(ctx, &autoscaling.DescribeAutoScalingGroupsInput{
		Filters: []asgtypes.Filter{
			{Name: aws.String(awstags.TagFilterName("managed")), Values: []string{"true"}},
			{Name: aws.String(awstags.TagFilterName("project_id")), Values: []string{s.projectID}},
			{Name: aws.String(awstags.TagFilterName("component")), Values: []string{"service"}},
		},
	})
	if err != nil {
		return fmt.Errorf("discovering service IAM role candidates: %w", err)
	}

	for _, group := range out.AutoScalingGroups {
		if serviceID := defaults.ServiceIDFromAWSResourceName(aws.ToString(group.AutoScalingGroupName)); serviceID != "" {
			s.serviceRoleCandidates[serviceID] = struct{}{}
		}
		for _, tag := range group.Tags {
			if aws.ToString(tag.Key) != "lvx-deploy:service_id" {
				continue
			}
			if serviceID := strings.TrimSpace(aws.ToString(tag.Value)); serviceID != "" {
				s.serviceRoleCandidates[serviceID] = struct{}{}
			}
		}
	}
	return nil
}

func serviceIAMRoleName(projectID, serviceID string) string {
	return defaults.ServiceAWSResourceName(projectID, serviceID)
}

func isIAMNotFoundError(err error) bool {
	return hasAWSErrorCode(err, "NoSuchEntity")
}

func isSMSecretNotFound(err error) bool {
	return hasAWSErrorCode(err, "ResourceNotFoundException") ||
		hasAWSErrorCode(err, "NotFound") ||
		hasAWSErrorCode(err, "SecretsManagerResourceNotFound")
}

func (s *Scanner) describeManagedSecret(ctx context.Context, secretID string) (*secretsmanager.DescribeSecretOutput, error) {
	secretID = strings.TrimSpace(secretID)
	if secretID == "" {
		return nil, nil
	}
	out, err := s.secretsManager.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{
		SecretId: aws.String(secretID),
	})
	if err != nil {
		if isSMSecretNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	// ForceDeleteWithoutRecovery is asynchronous. DescribeSecret may continue
	// returning the secret with DeletedDate set after LVX has successfully
	// scheduled deletion and cleared state. Treat it as absent so audit does not
	// offer a transient, already-deleting secret to prune.
	if out == nil || out.DeletedDate != nil {
		return nil, nil
	}
	return out, nil
}

func secretTagsFromDescribe(out *secretsmanager.DescribeSecretOutput) map[string]string {
	if out == nil {
		return nil
	}
	return toSMTagMap(out.Tags)
}

func (s *Scanner) scanDockerHubSecrets(ctx context.Context) ([]orphan.Record, int, error) {
	secretName := defaults.DockerHubPullThroughCacheSecretName(s.projectID)
	out, err := s.describeManagedSecret(ctx, secretName)
	if err != nil {
		return nil, 0, fmt.Errorf("describing Docker Hub secret %q: %w", secretName, err)
	}
	if out == nil {
		return nil, 0, nil
	}

	tagMap := secretTagsFromDescribe(out)
	if awstags.TagValue(tagMap, "project_id") != s.projectID || awstags.TagValue(tagMap, "secret_type") != "docker_hub" {
		return nil, 0, nil
	}
	if !s.hasManagedTags(tagMap) {
		return nil, 0, nil
	}

	secretARN := aws.ToString(out.ARN)
	if resourceIDMatchesKnown(secretARN, s.project.DockerHubSecretARN) {
		return nil, 1, nil
	}

	return []orphan.Record{{
		Provider:      "aws",
		Region:        s.region,
		ComponentID:   s.projectID,
		ResourceType:  "docker_hub_secret",
		ResourceID:    secretARN,
		Service:       "secretsmanager",
		Reason:        orphan.ReasonDockerHubSecretNotInState,
		DeletionOrder: deletionOrderDockerHubSecret,
	}}, 1, nil
}

func (s *Scanner) scanHuggingFaceSecrets(ctx context.Context) ([]orphan.Record, int, error) {
	secretName := defaults.ProjectCredentialSecretName(s.projectID, defaults.ProjectSecretHuggingFaceSuffix)
	out, err := s.describeManagedSecret(ctx, secretName)
	if err != nil {
		return nil, 0, fmt.Errorf("describing Hugging Face secret %q: %w", secretName, err)
	}
	if out == nil {
		return nil, 0, nil
	}

	tagMap := secretTagsFromDescribe(out)
	if awstags.TagValue(tagMap, "project_id") != s.projectID || awstags.TagValue(tagMap, "secret_type") != "hugging_face" {
		return nil, 0, nil
	}
	if !s.hasManagedTags(tagMap) {
		return nil, 0, nil
	}

	secretARN := aws.ToString(out.ARN)
	if resourceIDMatchesKnown(secretARN, s.project.HuggingFaceSecretARN) {
		return nil, 1, nil
	}

	return []orphan.Record{{
		Provider:      "aws",
		Region:        s.region,
		ComponentID:   s.projectID,
		ResourceType:  "hugging_face_secret",
		ResourceID:    secretARN,
		Service:       "secretsmanager",
		Reason:        orphan.ReasonHuggingFaceSecretNotInState,
		DeletionOrder: deletionOrderHuggingFaceSecret,
	}}, 1, nil
}

func (s *Scanner) scanKeySecrets(ctx context.Context) ([]orphan.Record, int, error) {
	var records []orphan.Record
	scanned := 0

	for keyID := range s.keyIDs {
		secretName := defaults.ProjectKeySecretName(s.projectID, keyID)
		out, err := s.describeManagedSecret(ctx, secretName)
		if err != nil {
			return nil, scanned, fmt.Errorf("describing key secret %q: %w", secretName, err)
		}
		if out == nil {
			continue
		}

		tagMap := secretTagsFromDescribe(out)
		if awstags.TagValue(tagMap, "project_id") != s.projectID || awstags.TagValue(tagMap, "secret_type") != "api_key" {
			continue
		}
		if !s.hasManagedTags(tagMap) {
			continue
		}
		scanned++

		secretARN := aws.ToString(out.ARN)
		if _, ok := s.keySecretARNs[secretARN]; ok {
			continue
		}

		componentID := awstags.TagValue(tagMap, "key_id")
		records = append(records, orphan.Record{
			Provider:      "aws",
			Region:        s.region,
			ComponentID:   componentID,
			ResourceType:  "key_secret",
			ResourceID:    secretARN,
			Service:       "secretsmanager",
			Reason:        orphan.ReasonKeySecretNotInState,
			DeletionOrder: deletionOrderKeySecret,
		})
	}

	return records, scanned, nil
}

func (s *Scanner) scanServiceIAMRoles(ctx context.Context) ([]orphan.Record, int, error) {
	records := make([]orphan.Record, 0)
	scanned := 0

	for serviceID := range s.serviceRoleCandidates {
		if _, known := s.serviceIDs[serviceID]; known {
			continue
		}

		roleName := serviceIAMRoleName(s.projectID, serviceID)
		tagsOut, err := s.iam.ListRoleTags(ctx, &iam.ListRoleTagsInput{
			RoleName: aws.String(roleName),
		})
		if err != nil {
			if isIAMNotFoundError(err) {
				continue
			}
			return nil, scanned, fmt.Errorf("reading tags for IAM role %s: %w", roleName, err)
		}
		scanned++

		tagMap := toIAMTagMap(tagsOut.Tags)
		if !s.hasManagedTags(tagMap) {
			continue
		}

		record, ok := s.orphanServiceRecord("iam_role", roleName, tagMap, deletionOrderServiceIAMRole)
		if ok {
			record.Service = "iam"
			records = append(records, record)
		}
	}

	return records, scanned, nil
}
