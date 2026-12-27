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

package image

import (
	"context"
	"fmt"
	"lvx-deploy/internal/deploy/deployment"
	"strings"
	"time"

	"lvx-deploy/internal/defaults"
	"lvx-deploy/internal/deploy/providers/aws/imageops"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types"
	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Provider exposes the AWS clients needed for image delete.
type Provider interface {
	ImageClients(region string) (Clients, error)
	ProjectID() string
	PurgeImageBuildArtifacts(ctx context.Context, bucket, imageID string) error
}

type EC2DeleteAPI interface {
	DescribeImages(context.Context, *ec2.DescribeImagesInput, ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error)
	DescribeSnapshots(context.Context, *ec2.DescribeSnapshotsInput, ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error)
	CreateTags(context.Context, *ec2.CreateTagsInput, ...func(*ec2.Options)) (*ec2.CreateTagsOutput, error)
	DeregisterImage(context.Context, *ec2.DeregisterImageInput, ...func(*ec2.Options)) (*ec2.DeregisterImageOutput, error)
	DeleteSnapshot(context.Context, *ec2.DeleteSnapshotInput, ...func(*ec2.Options)) (*ec2.DeleteSnapshotOutput, error)
}

// S3HeadAPI checks whether image build artifacts remain.
type S3HeadAPI interface {
	HeadObject(context.Context, *s3.HeadObjectInput, ...func(*s3.Options)) (*s3.HeadObjectOutput, error)
}

// Clients contains typed image deletion and audit dependencies.
type Clients struct {
	EC2 EC2DeleteAPI
	S3  S3HeadAPI
}

// DeleteStepObserver receives delete step transitions.
type DeleteStepObserver func(event deployment.StepEvent) error

type deleteStep struct {
	key   string
	name  string
	fn    func(context.Context) error
	ready func(context.Context) (bool, string)
}

// DeleteDeployer removes AWS resources for a built image.
type DeleteDeployer struct {
	provider     Provider
	image        state.Image
	region       string
	bucket       string
	amiID        string
	stepObserver DeleteStepObserver

	clientSet *Clients
}

// NewDeleteDeployer creates a delete deployer for the given image state entry.
func NewDeleteDeployer(provider Provider, image state.Image, region, bucket string) *DeleteDeployer {
	return &DeleteDeployer{
		provider: provider,
		image:    image,
		region:   region,
		bucket:   bucket,
		amiID:    strings.TrimSpace(image.Build.Destination.AMIID),
	}
}

// SetDeleteStepObserver registers a callback for step transitions.
func (d *DeleteDeployer) SetDeleteStepObserver(observer DeleteStepObserver) {
	d.stepObserver = observer
}

// Delete deregisters the built AMI and its snapshots. Idempotent when the AMI is already gone.
func (d *DeleteDeployer) Delete(ctx context.Context) error {
	if err := d.emitStepEvent(ctx, types.StepAWSImageDeleteStart, types.ImageStepDisplayName[types.StepAWSImageDeleteStart], state.StatusRunning, "", ""); err != nil {
		return err
	}

	steps := d.deleteSteps()
	for _, step := range steps {
		if step.fn == nil || step.ready == nil {
			return fmt.Errorf("missing execute/readiness binding for image step %s", step.key)
		}
	}
	for _, step := range steps {
		if skip, reason := step.ready(ctx); skip {
			if err := d.emitStepEvent(ctx, step.key, step.name, state.StatusSkipped, reason, ""); err != nil {
				return fmt.Errorf("failed to emit skipped step event for %s: %w", step.key, err)
			}
			continue
		}

		if err := d.emitStepEvent(ctx, step.key, step.name, state.StatusRunning, "", ""); err != nil {
			return fmt.Errorf("failed to emit running step event for %s: %w", step.key, err)
		}

		if err := step.fn(ctx); err != nil {
			if observerErr := d.emitStepEvent(ctx, step.key, step.name, state.StatusFailed, "", err.Error()); observerErr != nil {
				return fmt.Errorf("failed to emit failed step event for %s: %w", step.key, observerErr)
			}
			return err
		}

		if err := d.emitStepEvent(ctx, step.key, step.name, state.StatusSuccess, "", ""); err != nil {
			return fmt.Errorf("failed to emit success step event for %s: %w", step.key, err)
		}
	}

	if err := d.emitStepEvent(ctx, types.StepAWSImageDeleteComplete, types.ImageStepDisplayName[types.StepAWSImageDeleteComplete], state.StatusSuccess, "", ""); err != nil {
		return err
	}

	return nil
}

func (d *DeleteDeployer) deleteSteps() []deleteStep {
	bindings := map[string]deleteStep{
		types.StepAWSImageDeregisterAMI: {fn: d.deregisterAMI, ready: d.launchImageAbsent},
		types.StepAWSImageS3Purge:       {fn: d.purgeS3, ready: d.buildArtifactsAbsent},
	}
	var steps []deleteStep
	for _, descriptor := range types.ImageSteps.Steps(types.StepSequenceDelete) {
		if descriptor.Phase == types.StepPhaseLifecycle {
			continue
		}
		step := bindings[descriptor.Key]
		step.key = descriptor.Key
		step.name = descriptor.Name
		steps = append(steps, step)
	}
	return steps
}

func (d *DeleteDeployer) launchImageAbsent(ctx context.Context) (bool, string) {
	if d.amiID != "" || len(d.image.Build.Destination.RootSnapshotIDs) > 0 || d.hasTaggedImageSnapshots(ctx) {
		return false, ""
	}
	return true, "no launch image or snapshots to remove"
}

func (d *DeleteDeployer) buildArtifactsAbsent(ctx context.Context) (bool, string) {
	if d.bucket == "" {
		return true, "project storage bucket is not configured"
	}
	if d.image.ID == "" {
		return true, "image ID is missing"
	}
	gone, err := d.imageS3ArtifactsGone(ctx)
	if err != nil {
		return false, ""
	}
	if gone {
		return true, "build artifacts already absent in S3"
	}
	return false, ""
}

func (d *DeleteDeployer) auditDeleteReadiness(ctx context.Context) map[string]bool {
	readiness := map[string]bool{
		types.StepAWSImageDeleteStart:    true,
		types.StepAWSImageDeleteComplete: true,
		types.StepAWSImageDeregisterAMI:  d.amiID == "" && len(d.image.Build.Destination.RootSnapshotIDs) == 0 && !d.hasTaggedImageSnapshots(ctx),
		types.StepAWSImageS3Purge:        d.bucket == "" || d.image.ID == "",
	}

	if !readiness[types.StepAWSImageS3Purge] {
		gone, err := d.imageS3ArtifactsGone(ctx)
		if err == nil && gone {
			readiness[types.StepAWSImageS3Purge] = true
		}
	}

	return readiness
}

func (d *DeleteDeployer) purgeS3(ctx context.Context) error {
	return d.provider.PurgeImageBuildArtifacts(ctx, d.bucket, d.image.ID)
}

func (d *DeleteDeployer) imageS3ArtifactsGone(ctx context.Context) (bool, error) {
	if d.region == "" {
		return false, fmt.Errorf("region is required for image S3 purge audit")
	}
	clients, err := d.clientsForRegion()
	if err != nil {
		return false, err
	}
	if clients.S3 == nil {
		return false, fmt.Errorf("image S3 audit client is not configured")
	}
	client := clients.S3
	keys := []string{
		defaults.ImageBuildTaskKey(d.image.ID),
		defaults.ImageBuildWorkerHeartbeatKey(d.image.ID),
	}
	for _, key := range keys {
		_, err := client.HeadObject(ctx, &s3.HeadObjectInput{
			Bucket: aws.String(d.bucket),
			Key:    aws.String(key),
		})
		if err == nil {
			return false, nil
		}
		// Treat missing object as gone; other errors fail closed (do not skip).
		if !isS3NotFound(err) {
			return false, err
		}
	}
	return true, nil
}

func isS3NotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "nosuchkey") || strings.Contains(msg, "notfound") || strings.Contains(msg, "404")
}

func (d *DeleteDeployer) deregisterAMI(ctx context.Context) error {
	ec2Client, err := d.newEC2Client()
	if err != nil {
		return err
	}

	snapshotIDs, err := d.collectImageSnapshotIDs(ctx, ec2Client)
	if err != nil {
		return err
	}

	projectID := d.provider.ProjectID()
	if d.amiID != "" {
		if err := d.ensureEC2ResourceTags(ctx, ec2Client, d.amiID, AMITagMap(projectID, d.image.ID, d.image.BundleName)); err != nil {
			if !isImageNotFound(err) {
				return fmt.Errorf("tag AMI %s before delete: %w", d.amiID, err)
			}
		}
	}

	snapTagMap := SnapshotTagMap(projectID, d.image.ID)
	for _, snapshotID := range snapshotIDs {
		if err := d.ensureEC2ResourceTags(ctx, ec2Client, snapshotID, snapTagMap); err != nil {
			if !isSnapshotNotFound(err) {
				return fmt.Errorf("tag snapshot %s before delete: %w", snapshotID, err)
			}
		}
	}

	if d.amiID != "" {
		err = imageops.Deregister(ctx, ec2Client, d.amiID)
		if err != nil && !isImageNotFound(err) {
			return fmt.Errorf("failed to deregister AMI %s: %w", d.amiID, err)
		}
	}

	for _, snapshotID := range snapshotIDs {
		delErr := imageops.DeleteSnapshot(ctx, ec2Client, snapshotID)
		if delErr != nil && !isSnapshotNotFound(delErr) {
			return fmt.Errorf("failed to delete snapshot %s for AMI %s: %w", snapshotID, d.amiID, delErr)
		}
	}

	return nil
}

func (d *DeleteDeployer) collectImageSnapshotIDs(ctx context.Context, ec2Client EC2DeleteAPI) ([]string, error) {
	seen := map[string]struct{}{}
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}

	for _, id := range d.image.Build.Destination.RootSnapshotIDs {
		add(id)
	}

	if d.amiID != "" {
		fromAMI, err := d.snapshotIDsForAMI(ctx, ec2Client, d.amiID)
		if err != nil {
			return nil, err
		}
		for _, id := range fromAMI {
			add(id)
		}
	}

	tagged, err := d.taggedSnapshotIDsForImage(ctx, ec2Client)
	if err != nil {
		return nil, err
	}
	for _, id := range tagged {
		add(id)
	}

	return out, nil
}

func (d *DeleteDeployer) taggedSnapshotIDsForImage(ctx context.Context, ec2Client EC2DeleteAPI) ([]string, error) {
	projectID := d.provider.ProjectID()
	if projectID == "" || d.image.ID == "" {
		return nil, nil
	}
	filters := []ec2types.Filter{
		{Name: aws.String(awstags.TagFilterName("managed")), Values: []string{"true"}},
		{Name: aws.String(awstags.TagFilterName("project_id")), Values: []string{projectID}},
		{Name: aws.String(awstags.TagFilterName("image_id")), Values: []string{d.image.ID}},
	}
	out, err := ec2Client.DescribeSnapshots(ctx, &ec2.DescribeSnapshotsInput{Filters: filters})
	if err != nil {
		return nil, fmt.Errorf("describe tagged snapshots for image %s: %w", d.image.ID, err)
	}
	ids := make([]string, 0, len(out.Snapshots))
	for _, snap := range out.Snapshots {
		if id := aws.ToString(snap.SnapshotId); id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (d *DeleteDeployer) hasTaggedImageSnapshots(ctx context.Context) bool {
	ec2Client, err := d.newEC2Client()
	if err != nil {
		return false
	}
	ids, err := d.taggedSnapshotIDsForImage(ctx, ec2Client)
	return err == nil && len(ids) > 0
}

func (d *DeleteDeployer) ensureEC2ResourceTags(ctx context.Context, ec2Client EC2DeleteAPI, resourceID string, tagMap map[string]string) error {
	if resourceID == "" || len(tagMap) == 0 {
		return nil
	}
	_, err := ec2Client.CreateTags(ctx, &ec2.CreateTagsInput{
		Resources: []string{resourceID},
		Tags:      awstags.ToEC2Tags(tagMap),
	})
	return err
}

func (d *DeleteDeployer) snapshotIDsForAMI(ctx context.Context, ec2Client EC2DeleteAPI, amiID string) ([]string, error) {
	out, err := ec2Client.DescribeImages(ctx, &ec2.DescribeImagesInput{
		ImageIds: []string{amiID},
	})
	if err != nil {
		if isImageNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to describe AMI %s: %w", amiID, err)
	}
	if len(out.Images) == 0 {
		return nil, nil
	}

	var snapshotIDs []string
	for _, bdm := range out.Images[0].BlockDeviceMappings {
		if bdm.Ebs != nil && bdm.Ebs.SnapshotId != nil {
			snapshotIDs = append(snapshotIDs, aws.ToString(bdm.Ebs.SnapshotId))
		}
	}
	return snapshotIDs, nil
}

func (d *DeleteDeployer) clientsForRegion() (Clients, error) {
	if d.region == "" {
		return Clients{}, fmt.Errorf("region is required for image delete")
	}
	if d.clientSet != nil {
		return *d.clientSet, nil
	}
	clients, err := d.provider.ImageClients(d.region)
	if err != nil {
		return Clients{}, err
	}
	d.clientSet = &clients
	return clients, nil
}

func (d *DeleteDeployer) newEC2Client() (EC2DeleteAPI, error) {
	clients, err := d.clientsForRegion()
	if err != nil {
		return nil, err
	}
	if clients.EC2 == nil {
		return nil, fmt.Errorf("image EC2 deletion client is not configured")
	}
	return clients.EC2, nil
}

func (d *DeleteDeployer) emitStepEvent(_ context.Context, stepKey, stepName string, status state.Status, message, errMsg string) error {
	if d.stepObserver == nil {
		return nil
	}
	return d.stepObserver(deployment.StepEvent{
		Component: "image", ComponentID: d.image.ID, Operation: "DELETE",
		StepKey:   stepKey,
		StepName:  stepName,
		Status:    status,
		Message:   message,
		Error:     errMsg,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	})
}

func isImageNotFound(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "invalidamiid")
}

func isSnapshotNotFound(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "invalidsnapshot")
}

// AMITagMap returns standardized tags for a built image AMI.
func AMITagMap(projectID, imageID, bundleName string) map[string]string {
	return awstags.WithName(
		awstags.BuildLvxTagMap(awstags.Context{
			ProjectID:   projectID,
			Component:   "image",
			ComponentID: imageID,
			Resource:    "ami",
		}),
		defaults.ImageAMINameTag(projectID, imageID, bundleName),
	)
}

// SnapshotTagMap returns standardized tags for a built image root snapshot.
func SnapshotTagMap(projectID, imageID string) map[string]string {
	return awstags.WithName(
		awstags.BuildLvxTagMap(awstags.Context{
			ProjectID:   projectID,
			Component:   "image",
			ComponentID: imageID,
			Resource:    "snapshot",
		}),
		defaults.ImageRootSnapshotName(imageID),
	)
}
