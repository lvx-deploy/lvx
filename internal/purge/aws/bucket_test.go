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
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type bucketFake struct {
	pages         int
	calls         []s3types.ObjectIdentifier
	bucketDeleted bool
	project       string
	partial       bool
	region        string
}

func (f *bucketFake) GetBucketLocation(_ context.Context, in *s3.GetBucketLocationInput, _ ...func(*s3.Options)) (*s3.GetBucketLocationOutput, error) {
	if aws.ToString(in.ExpectedBucketOwner) != "123456789012" {
		panic("wrong bucket owner")
	}
	region := f.region
	if region == "" {
		region = "us-west-2"
	}
	return &s3.GetBucketLocationOutput{LocationConstraint: s3types.BucketLocationConstraint(region)}, nil
}

func (f *bucketFake) GetBucketTagging(_ context.Context, in *s3.GetBucketTaggingInput, _ ...func(*s3.Options)) (*s3.GetBucketTaggingOutput, error) {
	if aws.ToString(in.ExpectedBucketOwner) != "123456789012" {
		panic("wrong bucket owner")
	}
	return &s3.GetBucketTaggingOutput{TagSet: []s3types.Tag{{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")}, {Key: aws.String("lvx-deploy:project_id"), Value: aws.String(f.project)}}}, nil
}
func (f *bucketFake) ListObjectVersions(_ context.Context, in *s3.ListObjectVersionsInput, _ ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error) {
	if aws.ToString(in.ExpectedBucketOwner) != "123456789012" || in.KeyMarker != nil {
		panic("expected owner and first page")
	}
	f.pages++
	if f.pages == 1 {
		return &s3.ListObjectVersionsOutput{IsTruncated: aws.Bool(true), Versions: []s3types.ObjectVersion{{Key: aws.String("model"), VersionId: aws.String("v1")}}}, nil
	}
	if f.pages == 2 {
		return &s3.ListObjectVersionsOutput{Versions: []s3types.ObjectVersion{{Key: aws.String("unversioned"), VersionId: aws.String("null")}}, DeleteMarkers: []s3types.DeleteMarkerEntry{{Key: aws.String("auth"), VersionId: aws.String("v2")}}}, nil
	}
	return &s3.ListObjectVersionsOutput{}, nil
}
func (f *bucketFake) DeleteObjects(_ context.Context, in *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	if aws.ToString(in.ExpectedBucketOwner) != "123456789012" {
		panic("wrong bucket owner")
	}
	f.calls = append(f.calls, in.Delete.Objects...)
	if f.partial {
		return &s3.DeleteObjectsOutput{Errors: []s3types.Error{{Code: aws.String("AccessDenied")}}}, nil
	}
	return &s3.DeleteObjectsOutput{}, nil
}
func (f *bucketFake) DeleteBucket(_ context.Context, in *s3.DeleteBucketInput, _ ...func(*s3.Options)) (*s3.DeleteBucketOutput, error) {
	if aws.ToString(in.ExpectedBucketOwner) != "123456789012" {
		panic("wrong bucket owner")
	}
	f.bucketDeleted = true
	return &s3.DeleteBucketOutput{}, nil
}
func TestDeleteProjectBucketRemovesVersionsAndMarkers(t *testing.T) {
	f := &bucketFake{project: "prj-test1234"}
	err := DeleteProjectBucket(context.Background(), f, "123456789012", "us-west-2", "prj-test1234", "lvx-deploy-123456789012-us-west-2-prj-test1234")
	if err != nil || !f.bucketDeleted || len(f.calls) != 3 || aws.ToString(f.calls[0].VersionId) != "v1" || aws.ToString(f.calls[1].VersionId) != "null" || aws.ToString(f.calls[2].VersionId) != "v2" {
		t.Fatalf("err %v fake %+v", err, f)
	}
}
func TestDeleteProjectBucketStopsOnOwnershipOrPartialFailure(t *testing.T) {
	for _, f := range []*bucketFake{{project: "prj-other123"}, {project: "prj-test1234", partial: true}} {
		err := DeleteProjectBucket(context.Background(), f, "123456789012", "us-west-2", "prj-test1234", "lvx-deploy-123456789012-us-west-2-prj-test1234")
		if err == nil || f.bucketDeleted {
			t.Fatalf("expected failure before bucket delete, err %v fake %+v", err, f)
		}
	}
}
func TestDeleteProjectBucketRejectsDifferentName(t *testing.T) {
	f := &bucketFake{project: "prj-test1234"}
	if err := DeleteProjectBucket(context.Background(), f, "123456789012", "us-west-2", "prj-test1234", "another-bucket"); err == nil || f.pages != 0 || f.bucketDeleted {
		t.Fatalf("expected rejection, got %v", err)
	}
}

func TestDeleteProjectBucketRejectsDifferentRegion(t *testing.T) {
	f := &bucketFake{project: "prj-test1234", region: "us-east-2"}
	if err := DeleteProjectBucket(context.Background(), f, "123456789012", "us-west-2", "prj-test1234", "lvx-deploy-123456789012-us-west-2-prj-test1234"); err == nil || f.pages != 0 || f.bucketDeleted {
		t.Fatalf("expected region rejection, got %v", err)
	}
}
