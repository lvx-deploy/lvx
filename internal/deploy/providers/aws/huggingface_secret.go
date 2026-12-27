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
	"errors"
	"fmt"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/state"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

// ensureProjectHuggingFaceSecret creates or updates the project-level Secrets Manager secret
// that holds the Hugging Face API token for model staging workers.
func ensureProjectHuggingFaceSecret(
	ctx context.Context,
	smClient secretsManagerAPI,
	projectID, token string,
	existing state.HuggingFaceSecret,
) (arn string, created bool, err error) {
	secretName := projectHuggingFaceSecretName(projectID)

	switch {
	case existing.CredentialsSecretARN == "":
		arn, err = createProjectHuggingFaceSecret(ctx, smClient, secretName, token, projectID)
		if err != nil {
			return "", false, err
		}
		return arn, true, nil

	default:
		_, err = smClient.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
			SecretId:     aws.String(existing.CredentialsSecretARN),
			SecretString: aws.String(token),
		})
		if err != nil {
			return "", false, fmt.Errorf("failed to update Hugging Face credentials secret: %w", err)
		}
		return existing.CredentialsSecretARN, false, nil
	}
}

func createProjectHuggingFaceSecret(
	ctx context.Context,
	smClient secretsManagerAPI,
	name, token, projectID string,
) (string, error) {
	tags := buildProjectHuggingFaceSecretTags(projectID)
	out, err := smClient.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name:         aws.String(name),
		SecretString: aws.String(token),
		Tags:         tags,
		Description:  aws.String(fmt.Sprintf("Hugging Face API token for LVX Deploy project %s", projectID)),
	})
	if err != nil {
		var alreadyExists *smtypes.ResourceExistsException
		if errors.As(err, &alreadyExists) {
			_, putErr := smClient.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
				SecretId:     aws.String(name),
				SecretString: aws.String(token),
			})
			if putErr != nil {
				return "", fmt.Errorf("failed to update existing Hugging Face credentials secret: %w", putErr)
			}
			arn, describeErr := describeSecretARN(ctx, smClient, name)
			if describeErr != nil {
				return "", fmt.Errorf("failed to recover existing Hugging Face credentials secret ARN: %w", describeErr)
			}
			return arn, nil
		}
		return "", fmt.Errorf("failed to create Hugging Face credentials secret: %w", err)
	}
	return aws.ToString(out.ARN), nil
}

func projectHuggingFaceSecretName(projectID string) string {
	return defaults.ProjectCredentialSecretName(projectID, defaults.ProjectSecretHuggingFaceSuffix)
}

func buildProjectHuggingFaceSecretTags(projectID string) []smtypes.Tag {
	tagMap := awstags.BuildLvxTagMap(awstags.Context{
		ProjectID:   projectID,
		Component:   "project",
		ComponentID: projectID,
		Resource:    "hugging_face_credentials",
	})
	tagMap[awstags.Key("secret_type")] = "hugging_face"

	tags := make([]smtypes.Tag, 0, len(tagMap))
	for k, v := range tagMap {
		k, v := k, v
		tags = append(tags, smtypes.Tag{
			Key:   aws.String(k),
			Value: aws.String(v),
		})
	}
	return tags
}
