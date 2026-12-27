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
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/state"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

func generateAPIKeyToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate API key token: %w", err)
	}
	return "lvx_" + base64.RawURLEncoding.EncodeToString(b), nil
}

func ensureKeySecret(
	ctx context.Context,
	smClient secretsManagerAPI,
	projectID, keyID, endpointID, token string,
	existingARN string,
) (arn string, created bool, err error) {
	secretName := defaults.ProjectKeySecretName(projectID, keyID)

	switch {
	case existingARN == "":
		arn, err = createKeySecret(ctx, smClient, secretName, token, projectID, keyID, endpointID)
		if err != nil {
			return "", false, err
		}
		return arn, true, nil

	default:
		_, err = smClient.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
			SecretId:     aws.String(existingARN),
			SecretString: aws.String(token),
		})
		if err != nil {
			return "", false, fmt.Errorf("failed to update API key secret: %w", err)
		}
		return existingARN, false, nil
	}
}

func createKeySecret(
	ctx context.Context,
	smClient secretsManagerAPI,
	name, token, projectID, keyID, endpointID string,
) (string, error) {
	tags := buildKeySecretTags(projectID, keyID, endpointID)
	out, err := smClient.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name:         aws.String(name),
		SecretString: aws.String(token),
		Tags:         tags,
		Description:  aws.String(fmt.Sprintf("LVX Deploy API key %s for project %s", keyID, projectID)),
	})
	if err != nil {
		var alreadyExists *smtypes.ResourceExistsException
		if errors.As(err, &alreadyExists) {
			_, putErr := smClient.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
				SecretId:     aws.String(name),
				SecretString: aws.String(token),
			})
			if putErr != nil {
				return "", fmt.Errorf("failed to update existing API key secret: %w", putErr)
			}
			return name, nil
		}
		return "", fmt.Errorf("failed to create API key secret: %w", err)
	}
	return aws.ToString(out.ARN), nil
}

func deleteKeySecret(ctx context.Context, smClient secretsManagerAPI, arn string) error {
	arn = aws.ToString(aws.String(arn))
	if arn == "" {
		return nil
	}
	_, err := smClient.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
		SecretId:                   aws.String(arn),
		ForceDeleteWithoutRecovery: aws.Bool(true),
	})
	if err != nil {
		var notFound *smtypes.ResourceNotFoundException
		if errors.As(err, &notFound) {
			return nil
		}
		return fmt.Errorf("failed to delete API key secret: %w", err)
	}
	return nil
}

func buildKeySecretTags(projectID, keyID, endpointID string) []smtypes.Tag {
	tagMap := awstags.BuildLvxTagMap(awstags.Context{
		ProjectID:   projectID,
		Component:   "key",
		ComponentID: keyID,
		Resource:    "api_key",
		LinkedIDs: map[string]string{
			"endpoint_id": endpointID,
		},
	})
	tagMap[awstags.Key("secret_type")] = "api_key"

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

func keySecretARNFromState(key state.Key) string {
	if key.AWS == nil {
		return ""
	}
	return key.AWS.SecretARN
}
