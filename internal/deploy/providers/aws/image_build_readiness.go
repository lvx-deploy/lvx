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
	"lvx-deploy/internal/deploy/providers/aws/workers/imagebuild"
	"strings"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types/common"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// imagebuild.EC2API is the EC2 subset needed for image build readiness checks.

// imageBuildArtifactReady reports whether the AMI referenced by the task exists and is available.
func imageBuildArtifactReady(
	ctx context.Context,
	ec2Client imagebuild.EC2API,
	task *common.StagingTask,
) (bool, error) {
	if task == nil || task.Destination.AMI == nil {
		return false, nil
	}
	amiID := strings.TrimSpace(task.Destination.AMI.AMIID)
	if amiID == "" {
		return false, nil
	}

	out, err := ec2Client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		ImageIds: []string{amiID},
	})
	if err != nil {
		if isEC2ImageNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("DescribeImages failed for AMI %s: %w", amiID, err)
	}
	if len(out.Images) == 0 {
		return false, nil
	}
	return out.Images[0].State == ec2types.ImageStateAvailable, nil
}

// imageBuildIsReady reports whether the build task succeeded and the AMI exists
// with the expected fingerprint tag.
func imageBuildIsReady(
	ctx context.Context,
	ec2Client imagebuild.EC2API,
	task *common.StagingTask,
) (bool, error) {
	if task == nil || task.Status != common.StagingTaskStatusSucceeded {
		return false, nil
	}
	if task.Destination.AMI == nil {
		return false, nil
	}
	amiID := strings.TrimSpace(task.Destination.AMI.AMIID)
	if amiID == "" {
		return false, nil
	}

	out, err := ec2Client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		ImageIds: []string{amiID},
	})
	if err != nil {
		if isEC2ImageNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("DescribeImages failed for AMI %s: %w", amiID, err)
	}
	if len(out.Images) == 0 {
		return false, nil
	}
	img := out.Images[0]
	if img.State != ec2types.ImageStateAvailable {
		return false, nil
	}

	expected := strings.TrimSpace(task.Destination.AMI.Fingerprint)
	if expected == "" {
		return true, nil
	}
	tagMap := make(map[string]string, len(img.Tags))
	for _, tag := range img.Tags {
		tagMap[awssdk.ToString(tag.Key)] = awssdk.ToString(tag.Value)
	}
	if tags.TagValue(tagMap, "fingerprint") == expected {
		return true, nil
	}
	return false, nil
}

func isEC2ImageNotFound(err error) bool {
	if err == nil {
		return false
	}
	return awsapierr.HasCode(err, "InvalidAMIID.NotFound") ||
		awsapierr.HasCode(err, "InvalidAMIID.NotFoundException")
}
