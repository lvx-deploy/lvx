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

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"

	"lvx-deploy/internal/awsregion"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types/common"
)

const maxLiveInventoryOutputBytes = 4 << 20

type liveProcessRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type execLiveProcessRunner struct{}

func (execLiveProcessRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	output, err := exec.CommandContext(ctx, name, args...).Output()
	if err == nil {
		return output, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if name == "aws" {
			if category := classifyLiveAWSError(exitErr.Stderr); category != "" {
				return nil, fmt.Errorf("aws exited with code %d (%s)", exitErr.ExitCode(), category)
			}
		}
		return nil, fmt.Errorf("%s exited with code %d", name, exitErr.ExitCode())
	}
	return nil, fmt.Errorf("start %s: %w", name, err)
}

// classifyLiveAWSError returns only fixed, non-sensitive categories. Raw AWS
// stderr can contain credentials, request data or local paths and is never logged.
func classifyLiveAWSError(stderr []byte) string {
	s := strings.ToLower(string(stderr))
	for _, entry := range []struct{ marker, category string }{
		{"expiredtoken", "expired AWS credentials"},
		{"token has expired", "expired AWS credentials"},
		{"unauthorizedssotoken", "expired AWS SSO session"},
		{"error when retrieving credentials", "AWS credential retrieval failed"},
		{"accessdenied", "AWS access denied"},
		{"forbidden", "AWS access denied"},
		{"nosuchkey", "S3 object missing"},
		{"nosuchbucket", "S3 bucket missing"},
		{"could not connect to the endpoint", "AWS endpoint connection failed"},
		{"requesttimeout", "AWS request timed out"},
	} {
		if strings.Contains(s, entry.marker) {
			return entry.category
		}
	}
	return ""
}

type liveTaggedResource struct {
	ARN       string
	Component string
	Resource  string
}

func (r liveTaggedResource) SanitizedARN() string {
	parts := strings.SplitN(r.ARN, ":", 6)
	if len(parts) == 6 && parts[0] == "arn" {
		parts[4] = "<account>"
		return strings.Join(parts, ":")
	}
	return r.ARN
}

type liveTagMappingOutput struct {
	ResourceTagMappingList []struct {
		ResourceARN string `json:"ResourceARN"`
		Tags        []struct {
			Key   string `json:"Key"`
			Value string `json:"Value"`
		} `json:"Tags"`
	} `json:"ResourceTagMappingList"`
}

type liveInventoryScope struct {
	ProjectID string
	Region    string
	Profile   string
}

// queryLiveProjectTagInventory invokes the AWS Resource Groups Tagging API
// through the already-required AWS CLI. Arguments are passed without a shell,
// and both LVX ownership tags scope the query to one validated project ID.
func queryLiveProjectTagInventory(ctx context.Context, runner liveProcessRunner, scope liveInventoryScope) ([]liveTaggedResource, error) {
	projectID := strings.TrimSpace(scope.ProjectID)
	if err := validateLiveComponentID(common.ComponentKindProject, projectID); err != nil {
		return nil, err
	}
	region := strings.TrimSpace(scope.Region)
	if err := awsregion.Validate(region); err != nil {
		return nil, err
	}
	if runner == nil {
		return nil, fmt.Errorf("inventory process runner is required")
	}
	args := []string{
		"resourcegroupstaggingapi",
		"get-resources",
		"--tag-filters",
		"Key=" + awstags.KeyManaged + ",Values=true",
		"Key=" + awstags.KeyProjectID + ",Values=" + projectID,
		"--output",
		"json",
		"--region",
		region,
		"--no-cli-pager",
	}
	if profile := strings.TrimSpace(scope.Profile); profile != "" {
		args = append(args, "--profile", profile)
	}
	output, err := runner.Run(ctx, "aws", args...)
	if err != nil {
		return nil, fmt.Errorf("query project-tag inventory: %w", err)
	}
	if len(output) > maxLiveInventoryOutputBytes {
		return nil, fmt.Errorf("project-tag inventory exceeded %d-byte limit", maxLiveInventoryOutputBytes)
	}
	var decoded liveTagMappingOutput
	if err := json.Unmarshal(output, &decoded); err != nil {
		return nil, fmt.Errorf("decode project-tag inventory: %w", err)
	}
	resources := make([]liveTaggedResource, 0, len(decoded.ResourceTagMappingList))
	for _, mapping := range decoded.ResourceTagMappingList {
		tagMap := make(map[string]string, len(mapping.Tags))
		for _, tag := range mapping.Tags {
			tagMap[tag.Key] = tag.Value
		}
		if !awstags.BelongsToDeployProject(tagMap, projectID) {
			return nil, fmt.Errorf("inventory returned resource outside project %s scope", projectID)
		}
		resources = append(resources, liveTaggedResource{
			ARN:       mapping.ResourceARN,
			Component: awstags.TagValue(tagMap, "component"),
			Resource:  awstags.TagValue(tagMap, "resource"),
		})
	}
	sort.Slice(resources, func(i, j int) bool {
		return resources[i].ARN < resources[j].ARN
	})
	return resources, nil
}
