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

	"lvx-deploy/internal/deploy/providers/aws/tags"
	"lvx-deploy/internal/types/common"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

type fakeEC2BuildClient struct {
	images []ec2types.Image
}

func (f *fakeEC2BuildClient) DescribeImages(_ context.Context, _ *ec2.DescribeImagesInput, _ ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error) {
	return &ec2.DescribeImagesOutput{Images: f.images}, nil
}

func TestImageBuildIsReady_FingerprintTagPrefixes(t *testing.T) {
	const fp = "sha256:abc"
	task := &common.StagingTask{
		Status: common.StagingTaskStatusSucceeded,
		Destination: common.StagingTaskDestination{
			Type: common.StagingDestinationTypeAMI,
			AMI: &common.StagingDestinationAMI{
				AMIID:       "ami-test",
				Fingerprint: fp,
			},
		},
	}

	for _, tagKey := range []string{tags.Key("fingerprint"), "lvx:fingerprint"} {
		t.Run(tagKey, func(t *testing.T) {
			client := &fakeEC2BuildClient{images: []ec2types.Image{{
				ImageId: awssdk.String("ami-test"),
				State:   ec2types.ImageStateAvailable,
				Tags: []ec2types.Tag{
					{Key: awssdk.String(tagKey), Value: awssdk.String(fp)},
				},
			}}}
			ready, err := imageBuildIsReady(context.Background(), client, task)
			if err != nil {
				t.Fatal(err)
			}
			if ready != (tagKey == tags.Key("fingerprint")) {
				t.Fatalf("unexpected readiness %v with tag key %q", ready, tagKey)
			}
		})
	}
}
