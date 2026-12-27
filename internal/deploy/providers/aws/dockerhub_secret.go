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
	"encoding/json"
	"errors"
	"fmt"
	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/types/state"
	"strings"

	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

// secretsManagerAPI is the subset of the Secrets Manager API used by ensureDockerHubSecret.
type secretsManagerAPI interface {
	CreateSecret(ctx context.Context, params *secretsmanager.CreateSecretInput, optFns ...func(*secretsmanager.Options)) (*secretsmanager.CreateSecretOutput, error)
	PutSecretValue(ctx context.Context, params *secretsmanager.PutSecretValueInput, optFns ...func(*secretsmanager.Options)) (*secretsmanager.PutSecretValueOutput, error)
	DeleteSecret(ctx context.Context, params *secretsmanager.DeleteSecretInput, optFns ...func(*secretsmanager.Options)) (*secretsmanager.DeleteSecretOutput, error)
}

type secretsManagerDescribeAPI interface {
	DescribeSecret(ctx context.Context, params *secretsmanager.DescribeSecretInput, optFns ...func(*secretsmanager.Options)) (*secretsmanager.DescribeSecretOutput, error)
}

// ensureDockerHubSecret creates or updates the Secrets Manager secret that holds Docker Hub
// credentials for ECR pull-through cache. AWS requires the secret name to begin with
// ecr-pullthroughcache/; the path mirrors project credentials as
// ecr-pullthroughcache/{project-id}/docker-hub (parallel to lvx-deploy/{project-id}/hugging-face).
func ensureDockerHubSecret(
	ctx context.Context,
	smClient secretsManagerAPI,
	projectID, username, token string,
	existing state.DockerHubSecret,
) (arn string, created bool, err error) {
	secretName := dockerHubSecretName(projectID)

	secretValue, err := buildDockerHubSecretValue(username, token)
	if err != nil {
		return "", false, fmt.Errorf("failed to build Docker Hub secret value: %w", err)
	}

	storedARN := storedDockerHubSecretARN(existing)
	var staleRefs []string
	if storedARN != "" && !secretARNMatchesName(storedARN, secretName) {
		staleRefs = append(staleRefs, storedARN)
		storedARN = ""
	}
	if existing.CredentialsSecretARN != "" && existing.CredentialsSecretARN != storedARN {
		staleRefs = appendUniqueSecretRefs(staleRefs, existing.CredentialsSecretARN)
	}

	switch {
	case storedARN == "":
		arn, err = createDockerHubSecret(ctx, smClient, secretName, secretValue, projectID, username)
		if err != nil {
			return "", false, err
		}
		if err := deleteDockerHubSecrets(ctx, smClient, staleRefs); err != nil {
			return "", false, err
		}
		return arn, true, nil

	default:
		_, err = smClient.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
			SecretId:     aws.String(storedARN),
			SecretString: aws.String(secretValue),
		})
		if err != nil {
			return "", false, fmt.Errorf("failed to update Docker Hub credentials secret: %w", err)
		}
		if err := deleteDockerHubSecrets(ctx, smClient, staleRefs); err != nil {
			return "", false, err
		}
		return storedARN, false, nil
	}
}

func createDockerHubSecret(
	ctx context.Context,
	smClient secretsManagerAPI,
	name, value, projectID, username string,
) (string, error) {
	tags := buildDockerHubSecretTags(projectID, username)
	out, err := smClient.CreateSecret(ctx, &secretsmanager.CreateSecretInput{
		Name:         aws.String(name),
		SecretString: aws.String(value),
		Tags:         tags,
		Description:  aws.String(fmt.Sprintf("Docker Hub credentials for ECR pull-through cache (project %s)", projectID)),
	})
	if err != nil {
		var alreadyExists *smtypes.ResourceExistsException
		if errors.As(err, &alreadyExists) {
			_, putErr := smClient.PutSecretValue(ctx, &secretsmanager.PutSecretValueInput{
				SecretId:     aws.String(name),
				SecretString: aws.String(value),
			})
			if putErr != nil {
				return "", fmt.Errorf("failed to update existing Docker Hub credentials secret: %w", putErr)
			}
			arn, describeErr := describeSecretARN(ctx, smClient, name)
			if describeErr != nil {
				return "", fmt.Errorf("failed to recover existing Docker Hub credentials secret ARN: %w", describeErr)
			}
			return arn, nil
		}
		return "", fmt.Errorf("failed to create Docker Hub credentials secret: %w", err)
	}
	return aws.ToString(out.ARN), nil
}

func describeSecretARN(ctx context.Context, smClient secretsManagerAPI, name string) (string, error) {
	describer, ok := smClient.(secretsManagerDescribeAPI)
	if !ok {
		return "", fmt.Errorf("Secrets Manager client does not support DescribeSecret")
	}
	out, err := describer.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{
		SecretId: aws.String(name),
	})
	if err != nil {
		return "", err
	}
	arn := aws.ToString(out.ARN)
	if arn == "" {
		return "", fmt.Errorf("DescribeSecret returned an empty ARN for %q", name)
	}
	return arn, nil
}

func dockerHubSecretName(projectID string) string {
	return defaults.DockerHubPullThroughCacheSecretName(projectID)
}

func buildDockerHubSecretValue(username, accessToken string) (string, error) {
	payload := struct {
		Username    string `json:"username"`
		AccessToken string `json:"accessToken"`
	}{
		Username:    username,
		AccessToken: accessToken,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func buildDockerHubSecretTags(projectID, username string) []smtypes.Tag {
	tagMap := awstags.BuildLvxTagMap(awstags.Context{
		ProjectID:   projectID,
		Component:   "project",
		ComponentID: projectID,
		Resource:    "docker_hub_credentials",
	})
	tagMap[awstags.Key("docker_hub_username")] = username
	tagMap[awstags.Key("secret_type")] = "docker_hub"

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

func storedDockerHubSecretARN(d state.DockerHubSecret) string {
	if isECRPullThroughCacheSecretARN(d.CredentialsSecretARN) {
		return d.CredentialsSecretARN
	}
	return ""
}

func isECRPullThroughCacheSecretARN(arn string) bool {
	return strings.Contains(arn, ":secret:ecr-pullthroughcache/")
}

func secretARNMatchesName(arn, secretName string) bool {
	const marker = ":secret:"
	idx := strings.Index(arn, marker)
	if idx == -1 {
		return false
	}
	rest := arn[idx+len(marker):]
	return strings.HasPrefix(rest, secretName+"-") || rest == secretName
}

func appendUniqueSecretRefs(base []string, refs ...string) []string {
	seen := make(map[string]struct{}, len(base))
	for _, ref := range base {
		seen[ref] = struct{}{}
	}
	for _, ref := range refs {
		if ref == "" {
			continue
		}
		if _, ok := seen[ref]; ok {
			continue
		}
		seen[ref] = struct{}{}
		base = append(base, ref)
	}
	return base
}

func deleteDockerHubSecrets(ctx context.Context, smClient secretsManagerAPI, refs []string) error {
	for _, ref := range refs {
		if ref == "" {
			continue
		}
		_, err := smClient.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{
			SecretId:                   aws.String(ref),
			ForceDeleteWithoutRecovery: aws.Bool(true),
		})
		if err != nil {
			var notFound *smtypes.ResourceNotFoundException
			if errors.As(err, &notFound) {
				continue
			}
			return fmt.Errorf("failed to delete Docker Hub credentials secret %q: %w", ref, err)
		}
	}
	return nil
}

func dockerHubSecretARNsForDelete(d state.DockerHubSecret) []string {
	if d.CredentialsSecretARN == "" {
		return nil
	}
	return []string{d.CredentialsSecretARN}
}
