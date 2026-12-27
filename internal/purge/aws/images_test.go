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
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type imageFake struct {
	image                         ec2types.Image
	snapshot                      ec2types.Snapshot
	imageDeletes, snapshotDeletes int
}

func (f *imageFake) DescribeImages(_ context.Context, in *ec2.DescribeImagesInput, _ ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error) {
	if len(in.Owners) != 1 || in.Owners[0] != "self" {
		panic("image owner must be restricted to self")
	}
	return &ec2.DescribeImagesOutput{Images: []ec2types.Image{f.image}}, nil
}
func (f *imageFake) DeregisterImage(context.Context, *ec2.DeregisterImageInput, ...func(*ec2.Options)) (*ec2.DeregisterImageOutput, error) {
	f.imageDeletes++
	return &ec2.DeregisterImageOutput{}, nil
}
func (f *imageFake) DescribeSnapshots(_ context.Context, in *ec2.DescribeSnapshotsInput, _ ...func(*ec2.Options)) (*ec2.DescribeSnapshotsOutput, error) {
	if len(in.OwnerIds) != 1 || in.OwnerIds[0] != "self" {
		panic("snapshot owner must be restricted to self")
	}
	return &ec2.DescribeSnapshotsOutput{Snapshots: []ec2types.Snapshot{f.snapshot}}, nil
}
func (f *imageFake) DeleteSnapshot(context.Context, *ec2.DeleteSnapshotInput, ...func(*ec2.Options)) (*ec2.DeleteSnapshotOutput, error) {
	f.snapshotDeletes++
	return &ec2.DeleteSnapshotOutput{}, nil
}
func tags(project string) []ec2types.Tag {
	return []ec2types.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String(project)}}
}
func TestDeleteAMILeavesBackingSnapshotsAlone(t *testing.T) {
	f := &imageFake{image: ec2types.Image{ImageId: aws.String("ami-1"), Tags: tags("prj-1"), BlockDeviceMappings: []ec2types.BlockDeviceMapping{{Ebs: &ec2types.EbsBlockDevice{SnapshotId: aws.String("snap-other")}}}}}
	if err := DeleteAMI(context.Background(), f, "prj-1", "ami-1"); err != nil {
		t.Fatal(err)
	}
	if f.imageDeletes != 1 || f.snapshotDeletes != 0 {
		t.Fatalf("unexpected delete calls: %+v", f)
	}
}
func TestDeleteImagesRejectsOtherProject(t *testing.T) {
	f := &imageFake{image: ec2types.Image{ImageId: aws.String("ami-1"), Tags: tags("prj-other")}, snapshot: ec2types.Snapshot{SnapshotId: aws.String("snap-1"), Tags: tags("prj-other")}}
	if err := DeleteAMI(context.Background(), f, "prj-1", "ami-1"); err == nil {
		t.Fatal("expected image ownership rejection")
	}
	if err := DeleteSnapshot(context.Background(), f, "prj-1", "snap-1"); err == nil {
		t.Fatal("expected snapshot ownership rejection")
	}
	if f.imageDeletes != 0 || f.snapshotDeletes != 0 {
		t.Fatalf("unexpected deletion: %+v", f)
	}
}
func TestDeleteSnapshotChecksExactID(t *testing.T) {
	f := &imageFake{snapshot: ec2types.Snapshot{SnapshotId: aws.String("snap-different"), Tags: tags("prj-1")}}
	if err := DeleteSnapshot(context.Background(), f, "prj-1", "snap-1"); err == nil || f.snapshotDeletes != 0 {
		t.Fatalf("expected mismatch rejection, got %v", err)
	}
	f.snapshot.SnapshotId = aws.String("snap-1")
	if err := DeleteSnapshot(context.Background(), f, "prj-1", "snap-1"); err != nil || f.snapshotDeletes != 1 {
		t.Fatalf("expected deletion, got %v", err)
	}
}
