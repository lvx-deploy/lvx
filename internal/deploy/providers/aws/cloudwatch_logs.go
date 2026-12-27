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
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	cloudwatchlogstypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/loggroups"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/common"
)

// createOrEnsureLogGroup creates the CloudWatch log group if it does not already exist,
// then sets the staging/build retention policy. Idempotent.
func createOrEnsureLogGroup(ctx context.Context, cw *cloudwatchlogs.Client, groupName string) error {
	_, err := cw.CreateLogGroup(ctx, &cloudwatchlogs.CreateLogGroupInput{
		LogGroupName: awssdk.String(groupName),
		Tags:         awstags.BuildLvxTagMap(awstags.Context{}),
	})
	if err != nil {
		var alreadyExists *cloudwatchlogstypes.ResourceAlreadyExistsException
		if !errors.As(err, &alreadyExists) {
			return fmt.Errorf("CreateLogGroup: %w", err)
		}
	}
	_, err = cw.PutRetentionPolicy(ctx, &cloudwatchlogs.PutRetentionPolicyInput{
		LogGroupName:    awssdk.String(groupName),
		RetentionInDays: awssdk.Int32(defaults.CloudWatchStagingLogRetentionDays),
	})
	if err != nil {
		return fmt.Errorf("PutRetentionPolicy: %w", err)
	}
	return nil
}

// createLogStream creates a CloudWatch log stream within groupName. Idempotent.
func createLogStream(ctx context.Context, cw *cloudwatchlogs.Client, groupName, streamName string) error {
	_, err := cw.CreateLogStream(ctx, &cloudwatchlogs.CreateLogStreamInput{
		LogGroupName:  awssdk.String(groupName),
		LogStreamName: awssdk.String(streamName),
	})
	if err != nil {
		var alreadyExists *cloudwatchlogstypes.ResourceAlreadyExistsException
		if !errors.As(err, &alreadyExists) {
			return fmt.Errorf("CreateLogStream: %w", err)
		}
	}
	return nil
}

// cleanupAssetCloudWatchLogs removes staging/build logs for a deleted asset.
// When deleteEntireGroup is true the whole project log group is removed (last asset of that kind).
// Otherwise only streams named <asset-id>-* are deleted; worker boot streams are kept.
func cleanupAssetCloudWatchLogs(
	ctx context.Context,
	cfg awssdk.Config,
	region, logGroupName, assetID string,
	deleteEntireGroup bool,
) error {
	if logGroupName == "" || assetID == "" {
		return nil
	}
	cw := cloudwatchlogs.NewFromConfig(cfg, func(opts *cloudwatchlogs.Options) {
		opts.Region = region
	})
	if deleteEntireGroup {
		return deleteCloudWatchLogGroup(ctx, cw, logGroupName)
	}
	return deleteCloudWatchLogStreamsWithPrefix(ctx, cw, logGroupName, assetID+"-")
}

func deleteCloudWatchLogGroup(ctx context.Context, cw *cloudwatchlogs.Client, groupName string) error {
	err := loggroups.Delete(ctx, cw, groupName)
	if err != nil && !isCloudWatchNotFound(err) {
		return fmt.Errorf("DeleteLogGroup %q: %w", groupName, err)
	}
	return nil
}

func deleteCloudWatchLogStreamsWithPrefix(ctx context.Context, cw *cloudwatchlogs.Client, groupName, prefix string) error {
	var nextToken *string
	for {
		out, err := cw.DescribeLogStreams(ctx, &cloudwatchlogs.DescribeLogStreamsInput{
			LogGroupName:        awssdk.String(groupName),
			LogStreamNamePrefix: awssdk.String(prefix),
			NextToken:           nextToken,
		})
		if err != nil {
			if isCloudWatchNotFound(err) {
				return nil
			}
			return fmt.Errorf("DescribeLogStreams %q prefix %q: %w", groupName, prefix, err)
		}
		for _, stream := range out.LogStreams {
			name := awssdk.ToString(stream.LogStreamName)
			if name == "" {
				continue
			}
			if _, err := cw.DeleteLogStream(ctx, &cloudwatchlogs.DeleteLogStreamInput{
				LogGroupName:  awssdk.String(groupName),
				LogStreamName: awssdk.String(name),
			}); err != nil && !isCloudWatchNotFound(err) {
				return fmt.Errorf("DeleteLogStream %q: %w", name, err)
			}
		}
		if out.NextToken == nil || *out.NextToken == "" {
			return nil
		}
		nextToken = out.NextToken
	}
}

func isCloudWatchNotFound(err error) bool {
	if err == nil {
		return false
	}
	var notFound *cloudwatchlogstypes.ResourceNotFoundException
	if errors.As(err, &notFound) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "resourcenotfoundexception")
}

func remainingModels(project *types.Project, excludeID string) int {
	return remainingAssets(project, excludeID, func(p *types.Project) []assetRef {
		out := make([]assetRef, 0, len(p.Assets.Models))
		for _, m := range p.Assets.Models {
			out = append(out, assetRef{id: m.ID, onDeploy: m.OnDeploy})
		}
		return out
	})
}

func remainingImages(project *types.Project, excludeID string) int {
	return remainingAssets(project, excludeID, func(p *types.Project) []assetRef {
		out := make([]assetRef, 0, len(p.Assets.Images))
		for _, img := range p.Assets.Images {
			out = append(out, assetRef{id: img.ID, onDeploy: img.OnDeploy})
		}
		return out
	})
}

type assetRef struct {
	id       string
	onDeploy common.Action
}

func remainingAssets(project *types.Project, excludeID string, listFn func(*types.Project) []assetRef) int {
	if project == nil {
		return 0
	}
	n := 0
	for _, a := range listFn(project) {
		if a.id == excludeID || a.onDeploy == common.ActionDelete {
			continue
		}
		n++
	}
	return n
}
