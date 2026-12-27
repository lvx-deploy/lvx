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

package runtimecache

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/defaults"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
)

// CacheRetentionDays is the age threshold for disposable ECR pull-through runtime caches.
const CacheRetentionDays = 30

// ECRRepositoryLister is the read-only ECR interface used for cache discovery.
type ECRRepositoryLister interface {
	DescribeRepositories(ctx context.Context, params *ecr.DescribeRepositoriesInput, optFns ...func(*ecr.Options)) (*ecr.DescribeRepositoriesOutput, error)
}

// ListRepositories lists ECR repository names under the given pull-through cache prefix.
func ListRepositories(ctx context.Context, client ECRRepositoryLister, projectID string) ([]string, error) {
	if client == nil {
		return nil, fmt.Errorf("ecr client is required")
	}
	base := defaults.RuntimePullThroughCachePrefix(projectID)
	if base == "" {
		return nil, fmt.Errorf("project ID is required to list runtime cache repositories")
	}
	prefix := base + "/"
	var names []string
	var nextToken *string
	for {
		out, err := client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{
			NextToken: nextToken,
		})
		if err != nil {
			return nil, fmt.Errorf("list ECR repositories: %w", err)
		}
		for _, repo := range out.Repositories {
			name := strings.TrimSpace(awssdk.ToString(repo.RepositoryName))
			if strings.HasPrefix(name, prefix) && len(name) > len(prefix) {
				names = append(names, name)
			}
		}
		if out.NextToken == nil {
			break
		}
		nextToken = out.NextToken
	}
	return names, nil
}
