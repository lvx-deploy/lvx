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
	"errors"
	"slices"
	"testing"

	"lvx-deploy/internal/types/state"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type fakeEC2DeleteClient struct {
	images              []ec2types.Image
	describeImagesErr   error
	snapshots           []ec2types.Snapshot
	describeSnapshotErr error
	tagErrors           map[string]error
	deregisterErr       error
	deleteErrors        map[string]error

	tagged       []string
	deregistered []string
	deleted      []string
}

func (f *fakeEC2DeleteClient) DescribeImages(context.Context, *ec2.DescribeImagesInput, ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error) {
	if f.describeImagesErr != nil {
		return nil, f.describeImagesErr
	}
	return &ec2.DescribeImagesOutput{Images: f.images}, nil
}

func (f *fakeEC2DeleteClient) DescribeSnapshots(context.Context, *ec2.DescribeSnapshotsInput, ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error) {
	if f.describeSnapshotErr != nil {
		return nil, f.describeSnapshotErr
	}
	return &ec2.DescribeSnapshotsOutput{Snapshots: f.snapshots}, nil
}

func (f *fakeEC2DeleteClient) CreateTags(_ context.Context, input *ec2.CreateTagsInput, _ ...func(*ec2.Options)) (*ec2.CreateTagsOutput, error) {
	for _, resourceID := range input.Resources {
		f.tagged = append(f.tagged, resourceID)
		if err := f.tagErrors[resourceID]; err != nil {
			return nil, err
		}
	}
	return &ec2.CreateTagsOutput{}, nil
}

func (f *fakeEC2DeleteClient) DeregisterImage(_ context.Context, input *ec2.DeregisterImageInput, _ ...func(*ec2.Options)) (*ec2.DeregisterImageOutput, error) {
	f.deregistered = append(f.deregistered, aws.ToString(input.ImageId))
	if f.deregisterErr != nil {
		return nil, f.deregisterErr
	}
	return &ec2.DeregisterImageOutput{}, nil
}

func (f *fakeEC2DeleteClient) DeleteSnapshot(_ context.Context, input *ec2.DeleteSnapshotInput, _ ...func(*ec2.Options)) (*ec2.DeleteSnapshotOutput, error) {
	snapshotID := aws.ToString(input.SnapshotId)
	f.deleted = append(f.deleted, snapshotID)
	if err := f.deleteErrors[snapshotID]; err != nil {
		return nil, err
	}
	return &ec2.DeleteSnapshotOutput{}, nil
}

func TestDeleteDeployer_DeregistersAMIAndDeduplicatesAllSnapshotSources(t *testing.T) {
	client := &fakeEC2DeleteClient{
		images: []ec2types.Image{{BlockDeviceMappings: []ec2types.BlockDeviceMapping{
			{Ebs: &ec2types.EbsBlockDevice{SnapshotId: aws.String("snap-ami")}},
			{Ebs: &ec2types.EbsBlockDevice{SnapshotId: aws.String("snap-shared")}},
		}}},
		snapshots: []ec2types.Snapshot{
			{SnapshotId: aws.String("snap-tagged")},
			{SnapshotId: aws.String("snap-shared")},
		},
		tagErrors:    map[string]error{},
		deleteErrors: map[string]error{},
	}
	provider := &fakeImageProvider{cfg: aws.Config{Region: "us-west-2"}, ec2: client}
	image := state.Image{
		Component:  state.ComponentIDName("img-test0001", "bundle"),
		BundleName: "bundle",
		Build: state.ImageBuild{Destination: state.ImageDestination{
			AMIID:           "ami-test0001",
			RootSnapshotIDs: []string{"snap-recorded", "snap-shared"},
		}},
	}

	deployer := NewDeleteDeployer(provider, image, "us-west-2", "")
	if err := deployer.Delete(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(client.deregistered, []string{"ami-test0001"}) {
		t.Fatalf("deregistered = %v", client.deregistered)
	}
	wantSnapshots := []string{"snap-recorded", "snap-shared", "snap-ami", "snap-tagged"}
	if !slices.Equal(client.deleted, wantSnapshots) {
		t.Fatalf("deleted snapshots = %v, want %v", client.deleted, wantSnapshots)
	}
	for _, resourceID := range append([]string{"ami-test0001"}, wantSnapshots...) {
		if !slices.Contains(client.tagged, resourceID) {
			t.Fatalf("resource %s was not tagged before delete; tagged=%v", resourceID, client.tagged)
		}
	}
}

func TestDeleteDeployer_AlreadyMissingAMIAndSnapshotsAreIdempotent(t *testing.T) {
	notFoundAMI := errors.New("InvalidAMIID.NotFound: image is gone")
	notFoundSnapshot := errors.New("InvalidSnapshot.NotFound: snapshot is gone")
	client := &fakeEC2DeleteClient{
		describeImagesErr: notFoundAMI,
		tagErrors: map[string]error{
			"ami-test0001":  notFoundAMI,
			"snap-test0001": notFoundSnapshot,
		},
		deregisterErr: notFoundAMI,
		deleteErrors:  map[string]error{"snap-test0001": notFoundSnapshot},
	}
	provider := &fakeImageProvider{cfg: aws.Config{Region: "us-west-2"}, ec2: client}
	image := state.Image{
		Component: state.ComponentID("img-test0001"),
		Build: state.ImageBuild{Destination: state.ImageDestination{
			AMIID:           "ami-test0001",
			RootSnapshotIDs: []string{"snap-test0001"},
		}},
	}

	if err := NewDeleteDeployer(provider, image, "us-west-2", "").Delete(context.Background()); err != nil {
		t.Fatalf("missing resources should converge: %v", err)
	}
}

func TestDeleteDeployer_PartialSnapshotFailureRetriesSafely(t *testing.T) {
	client := &fakeEC2DeleteClient{
		images:    []ec2types.Image{{}},
		tagErrors: map[string]error{},
		deleteErrors: map[string]error{
			"snap-b": errors.New("transient snapshot failure"),
		},
	}
	provider := &fakeImageProvider{cfg: aws.Config{Region: "us-west-2"}, ec2: client}
	image := state.Image{
		Component: state.ComponentID("img-test0001"),
		Build: state.ImageBuild{Destination: state.ImageDestination{
			AMIID:           "ami-test0001",
			RootSnapshotIDs: []string{"snap-a", "snap-b"},
		}},
	}

	deployer := NewDeleteDeployer(provider, image, "us-west-2", "")
	if err := deployer.Delete(context.Background()); err == nil {
		t.Fatal("expected first snapshot attempt to fail")
	}

	client.describeImagesErr = errors.New("InvalidAMIID.NotFound: image is gone")
	client.tagErrors["ami-test0001"] = client.describeImagesErr
	client.tagErrors["snap-a"] = errors.New("InvalidSnapshot.NotFound: snapshot is gone")
	client.deregisterErr = client.describeImagesErr
	client.deleteErrors["snap-a"] = client.tagErrors["snap-a"]
	delete(client.deleteErrors, "snap-b")
	if err := deployer.Delete(context.Background()); err != nil {
		t.Fatalf("retry should converge: %v", err)
	}
	if countString(client.deleted, "snap-a") != 2 || countString(client.deleted, "snap-b") != 2 {
		t.Fatalf("snapshot retries = %v", client.deleted)
	}
}

func TestDeleteDeployer_TagFailureStopsBeforeDeregister(t *testing.T) {
	client := &fakeEC2DeleteClient{
		images:       []ec2types.Image{{}},
		tagErrors:    map[string]error{"ami-test0001": errors.New("AccessDenied")},
		deleteErrors: map[string]error{},
	}
	provider := &fakeImageProvider{cfg: aws.Config{Region: "us-west-2"}, ec2: client}
	image := state.Image{
		Component: state.ComponentID("img-test0001"),
		Build:     state.ImageBuild{Destination: state.ImageDestination{AMIID: "ami-test0001"}},
	}

	err := NewDeleteDeployer(provider, image, "us-west-2", "").Delete(context.Background())
	if err == nil || len(client.deregistered) != 0 {
		t.Fatalf("tag failure error=%v deregistered=%v", err, client.deregistered)
	}
}

func countString(values []string, want string) int {
	count := 0
	for _, value := range values {
		if value == want {
			count++
		}
	}
	return count
}
