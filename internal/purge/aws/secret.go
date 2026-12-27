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

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"lvx-deploy/internal/awsapierr"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	purgecore "lvx-deploy/internal/purge"
)

type SecretAPI interface {
	DescribeSecret(context.Context, *secretsmanager.DescribeSecretInput, ...func(*secretsmanager.Options)) (*secretsmanager.DescribeSecretOutput, error)
	DeleteSecret(context.Context, *secretsmanager.DeleteSecretInput, ...func(*secretsmanager.Options)) (*secretsmanager.DeleteSecretOutput, error)
}

// DeleteProjectSecret verifies exact identity, namespace, and project tags. It
// never reads the secret value; deletion is irreversible after user confirmation.
func DeleteProjectSecret(ctx context.Context, client SecretAPI, scope purgecore.Scope, secretARN string) error {
	if client == nil || scope.AccountID == "" || scope.Region == "" || scope.ProjectID == "" {
		return fmt.Errorf("verified secrets scope and client are required")
	}
	parsed, err := arn.Parse(secretARN)
	if err != nil || parsed.Service != "secretsmanager" || parsed.Region != scope.Region || parsed.AccountID != scope.AccountID {
		return fmt.Errorf("secret ARN is outside the reviewed AWS scope")
	}
	out, err := client.DescribeSecret(ctx, &secretsmanager.DescribeSecretInput{SecretId: sdk.String(secretARN)})
	if awsapierr.HasCode(err, "ResourceNotFoundException") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("describe project secret: %w", err)
	}
	if out == nil || sdk.ToString(out.ARN) != secretARN {
		return fmt.Errorf("cannot verify project secret")
	}
	if out.DeletedDate != nil {
		return nil
	}
	name := sdk.ToString(out.Name)
	if !strings.HasPrefix(name, "lvx-deploy/"+scope.ProjectID+"/") && !strings.HasPrefix(name, "ecr-pullthroughcache/lvx-deploy/"+scope.ProjectID+"/") {
		return fmt.Errorf("secret is outside the project namespace")
	}
	tags := map[string]string{}
	for _, tag := range out.Tags {
		tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
	}
	if !awstags.BelongsToDeployProject(tags, scope.ProjectID) {
		return fmt.Errorf("secret is not tagged as managed by project %s", scope.ProjectID)
	}
	_, err = client.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: sdk.String(secretARN), ForceDeleteWithoutRecovery: sdk.Bool(true)})
	if awsapierr.HasCode(err, "ResourceNotFoundException") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete project secret: %w", err)
	}
	return nil
}
