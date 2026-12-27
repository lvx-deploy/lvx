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

// Package aws implements AWS operations used by lost-project purgecore.
package aws

import (
	"context"
	"fmt"
	"strings"

	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/deploy/providers/aws/imageops"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// ImageAPI is the subset needed for independent AMI and snapshot cleanup.
type ImageAPI interface {
	DescribeImages(context.Context, *ec2.DescribeImagesInput, ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error)
	DeregisterImage(context.Context, *ec2.DeregisterImageInput, ...func(*ec2.Options)) (*ec2.DeregisterImageOutput, error)
	DescribeSnapshots(context.Context, *ec2.DescribeSnapshotsInput, ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error)
	DeleteSnapshot(context.Context, *ec2.DeleteSnapshotInput, ...func(*ec2.Options)) (*ec2.DeleteSnapshotOutput, error)
}

// DeleteAMI verifies current ownership and deregisters the image only. Its
// backing snapshots are separate purge targets and are never implicitly deleted.
func DeleteAMI(ctx context.Context, client ImageAPI, projectID, imageID string) error {
	if client == nil || strings.TrimSpace(projectID) == "" || strings.TrimSpace(imageID) == "" {
		return fmt.Errorf("project ID, image ID and EC2 client are required")
	}
	out, err := client.DescribeImages(ctx, &ec2.DescribeImagesInput{Owners: []string{"self"}, ImageIds: []string{imageID}})
	if awsapierr.HasCode(err, "InvalidAMIID.NotFound") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("describe image %s: %w", imageID, err)
	}
	if out == nil || len(out.Images) != 1 || sdk.ToString(out.Images[0].ImageId) != imageID {
		return fmt.Errorf("cannot verify image %s", imageID)
	}
	if !projectTags(out.Images[0].Tags, projectID) {
		return fmt.Errorf("image %s is not tagged as managed by project %s", imageID, projectID)
	}
	err = imageops.Deregister(ctx, client, imageID)
	if awsapierr.HasCode(err, "InvalidAMIID.NotFound") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("deregister image %s: %w", imageID, err)
	}
	return nil
}

// DeleteSnapshot verifies the snapshot itself, including owner and project tags.
func DeleteSnapshot(ctx context.Context, client ImageAPI, projectID, snapshotID string) error {
	if client == nil || strings.TrimSpace(projectID) == "" || strings.TrimSpace(snapshotID) == "" {
		return fmt.Errorf("project ID, snapshot ID and EC2 client are required")
	}
	out, err := client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{OwnerIds: []string{"self"}, SnapshotIds: []string{snapshotID}})
	if awsapierr.HasCode(err, "InvalidSnapshot.NotFound") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("describe snapshot %s: %w", snapshotID, err)
	}
	if out == nil || len(out.Snapshots) != 1 || sdk.ToString(out.Snapshots[0].SnapshotId) != snapshotID {
		return fmt.Errorf("cannot verify snapshot %s", snapshotID)
	}
	if !projectTags(out.Snapshots[0].Tags, projectID) {
		return fmt.Errorf("snapshot %s is not tagged as managed by project %s", snapshotID, projectID)
	}
	err = imageops.DeleteSnapshot(ctx, client, snapshotID)
	if awsapierr.HasCode(err, "InvalidSnapshot.NotFound") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete snapshot %s: %w", snapshotID, err)
	}
	return nil
}

func projectTags(tags []ec2types.Tag, projectID string) bool {
	values := make(map[string]string, len(tags))
	for _, t := range tags {
		values[sdk.ToString(t.Key)] = sdk.ToString(t.Value)
	}
	return awstags.BelongsToDeployProject(values, projectID)
}
