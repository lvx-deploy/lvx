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

package purge

import (
	"context"
	"fmt"
	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudformation"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"lvx-deploy/internal/awsapierr"
	"lvx-deploy/internal/cloudbootstrap"
	"lvx-deploy/internal/defaults"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"strings"
)

type storageReader interface {
	ListBuckets(context.Context, *s3.ListBucketsInput, ...func(*s3.Options)) (*s3.ListBucketsOutput, error)
	GetBucketLocation(context.Context, *s3.GetBucketLocationInput, ...func(*s3.Options)) (*s3.GetBucketLocationOutput, error)
	GetBucketTagging(context.Context, *s3.GetBucketTaggingInput, ...func(*s3.Options)) (*s3.GetBucketTaggingOutput, error)
}
type stackReader interface {
	DescribeStacks(context.Context, *cloudformation.DescribeStacksInput, ...func(*cloudformation.Options)) (*cloudformation.DescribeStacksOutput, error)
}

func storageCandidates(ctx context.Context, o options, c storageReader) (map[string]struct{}, error) {
	found := map[string]struct{}{}
	var token *string
	expected := fmt.Sprintf(defaults.AWSStorageBucketNameFmt, o.accountID, strings.ToLower(o.region), strings.ToLower(o.projectID))
	for {
		page, err := c.ListBuckets(ctx, &s3.ListBucketsInput{ContinuationToken: token, MaxBuckets: sdk.Int32(1000)})
		if err != nil {
			return nil, fmt.Errorf("list account buckets: %w", err)
		}
		if page == nil {
			return nil, fmt.Errorf("empty bucket listing")
		}
		for _, bucket := range page.Buckets {
			name := sdk.ToString(bucket.Name)
			if !strings.Contains(name, o.projectID) {
				continue
			}
			loc, err := c.GetBucketLocation(ctx, &s3.GetBucketLocationInput{Bucket: sdk.String(name), ExpectedBucketOwner: sdk.String(o.accountID)})
			if err != nil {
				return nil, fmt.Errorf("read candidate bucket region: %w", err)
			}
			if loc == nil {
				return nil, fmt.Errorf("empty bucket region response")
			}
			region := string(loc.LocationConstraint)
			if region == "" {
				region = "us-east-1"
			}
			if region == "EU" {
				region = "eu-west-1"
			}
			if region != o.region {
				continue
			}
			tagged, err := c.GetBucketTagging(ctx, &s3.GetBucketTaggingInput{Bucket: sdk.String(name), ExpectedBucketOwner: sdk.String(o.accountID)})
			if awsapierr.HasCode(err, "NoSuchTagSet") {
				found["unclassified_bucket\t"+name] = struct{}{}
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("read candidate bucket tags: %w", err)
			}
			if tagged == nil {
				return nil, fmt.Errorf("empty bucket tag response")
			}
			tags := map[string]string{}
			for _, tag := range tagged.TagSet {
				tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
			}
			if !awstags.BelongsToDeployProject(tags, o.projectID) {
				found["unclassified_bucket\t"+name] = struct{}{}
				continue
			}
			if name == expected {
				found["project_storage_bucket\t"+name] = struct{}{}
			} else {
				found["unclassified_bucket\t"+name] = struct{}{}
			}
		}
		if page.ContinuationToken == nil || sdk.ToString(page.ContinuationToken) == "" {
			break
		}
		if sdk.ToString(page.ContinuationToken) == sdk.ToString(token) {
			return nil, fmt.Errorf("invalid bucket pagination")
		}
		token = page.ContinuationToken
	}
	return found, nil
}
func bootstrapCandidate(ctx context.Context, o options, c stackReader) (map[string]struct{}, error) {
	found := map[string]struct{}{}
	name := cloudbootstrap.BootstrapStackName(o.projectID)
	page, err := c.DescribeStacks(ctx, &cloudformation.DescribeStacksInput{StackName: sdk.String(name)})
	if cloudbootstrap.IsCFNStackNotFound(err) {
		return found, nil
	}
	if err != nil {
		return nil, fmt.Errorf("describe bootstrap stack: %w", err)
	}
	if page == nil || len(page.Stacks) != 1 || sdk.ToString(page.Stacks[0].StackName) != name || sdk.ToString(page.Stacks[0].StackId) == "" {
		return nil, fmt.Errorf("cannot verify bootstrap stack")
	}
	stack := page.Stacks[0]
	tags := map[string]string{}
	for _, tag := range stack.Tags {
		tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
	}
	kind := "bootstrap_stack"
	if !awstags.BelongsToDeployProject(tags, o.projectID) {
		kind = "unclassified_stack"
	}
	found[kind+"\t"+sdk.ToString(stack.StackId)] = struct{}{}
	return found, nil
}
