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

	"lvx-deploy/internal/orphan"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type fakeImageEC2Scanner struct {
	fakeNetworkEC2Scanner
	images []ec2types.Image
}

func (f *fakeImageEC2Scanner) DescribeImages(_ context.Context, _ *ec2.DescribeImagesInput, _ ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error) {
	return &ec2.DescribeImagesOutput{Images: f.images}, nil
}

func TestScanImages_MissingImageIDTagOrphaned(t *testing.T) {
	ec2Client := &fakeImageEC2Scanner{
		images: []ec2types.Image{{
			ImageId: aws.String("ami-untagged"),
			Name:    aws.String("lvx-prj-test-old"),
			Tags: []ec2types.Tag{
				{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
				{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test")},
				{Key: aws.String("lvx-deploy:component"), Value: aws.String("image")},
			},
		}},
	}

	scanner, err := NewScannerWithAll(
		"prj-test", "us-west-2",
		true, NetworkResources{}, ProjectResources{},
		ClaimSets{},
		ec2Client, nil, nil, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	records, scanned, err := scanner.scanImages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if scanned != 1 {
		t.Fatalf("scanned=%d want 1", scanned)
	}
	if len(records) != 1 {
		t.Fatalf("records=%d want 1: %+v", len(records), records)
	}
	got := records[0]
	if got.ResourceID != "ami-untagged" {
		t.Fatalf("ResourceID=%q", got.ResourceID)
	}
	if got.Reason != orphan.ReasonMissingImageIDTag {
		t.Fatalf("Reason=%q want %q", got.Reason, orphan.ReasonMissingImageIDTag)
	}
}

func TestScanImages_CurrentImageClaimedByComponentID(t *testing.T) {
	ec2Client := &fakeImageEC2Scanner{
		images: []ec2types.Image{{
			ImageId: aws.String("ami-current"),
			Tags: []ec2types.Tag{
				{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
				{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test")},
				{Key: aws.String("lvx-deploy:component"), Value: aws.String("image")},
				{Key: aws.String("lvx-deploy:image_id"), Value: aws.String("img-keep")},
			},
		}},
	}

	scanner, err := NewScannerWithAll(
		"prj-test", "us-west-2",
		true, NetworkResources{}, ProjectResources{},
		ClaimSets{ImageIDs: []string{"img-keep"}},
		ec2Client, nil, nil, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	records, scanned, err := scanner.scanImages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if scanned != 1 {
		t.Fatalf("scanned=%d want 1", scanned)
	}
	if len(records) != 0 {
		t.Fatalf("expected claimed image not orphaned, got %+v", records)
	}
}

func TestScanImages_ClaimedByAMIID(t *testing.T) {
	ec2Client := &fakeImageEC2Scanner{
		images: []ec2types.Image{{
			ImageId: aws.String("ami-in-state"),
			Tags: []ec2types.Tag{
				{Key: aws.String("lvx-deploy:managed"), Value: aws.String("true")},
				{Key: aws.String("lvx-deploy:project_id"), Value: aws.String("prj-test")},
				{Key: aws.String("lvx-deploy:component"), Value: aws.String("image")},
				{Key: aws.String("lvx-deploy:image_id"), Value: aws.String("img-gone-from-ids")},
			},
		}},
	}

	scanner, err := NewScannerWithAll(
		"prj-test", "us-west-2",
		true, NetworkResources{}, ProjectResources{},
		ClaimSets{ImageIDs: []string{"ami-in-state"}},
		ec2Client, nil, nil, nil, nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	records, _, err := scanner.scanImages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("expected AMI ID claim to keep image, got %+v", records)
	}
}

func TestResolveImageComponentID(t *testing.T) {
	if got := resolveImageComponentID(map[string]string{
		"lvx-deploy:image_id": "img-1",
	}); got != "img-1" {
		t.Fatalf("got %q", got)
	}
	if got := resolveImageComponentID(map[string]string{
		"lvx-deploy:service_image_id": "sim-1",
	}); got != "" {
		t.Fatalf("unexpected component id from non-canonical tag: %q", got)
	}
}
