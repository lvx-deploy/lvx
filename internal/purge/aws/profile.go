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
	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"lvx-deploy/internal/awsapierr"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	purgecore "lvx-deploy/internal/purge"
	"strings"
)

type ProfileAPI interface {
	GetInstanceProfile(context.Context, *iam.GetInstanceProfileInput, ...func(*iam.Options)) (*iam.GetInstanceProfileOutput, error)
	ListInstanceProfileTags(context.Context, *iam.ListInstanceProfileTagsInput, ...func(*iam.Options)) (*iam.ListInstanceProfileTagsOutput, error)
	DeleteInstanceProfile(context.Context, *iam.DeleteInstanceProfileInput, ...func(*iam.Options)) (*iam.DeleteInstanceProfileOutput, error)
}

// DeleteEmptyProjectProfile never detaches roles from a standalone profile.
func DeleteEmptyProjectProfile(ctx context.Context, c ProfileAPI, scope purgecore.Scope, name string) error {
	if c == nil || scope.AccountID == "" || scope.ProjectID == "" || !strings.HasPrefix(name, "lvx-"+scope.ProjectID+"-") {
		return fmt.Errorf("instance profile is outside the reviewed project scope")
	}
	out, err := c.GetInstanceProfile(ctx, &iam.GetInstanceProfileInput{InstanceProfileName: sdk.String(name)})
	if awsapierr.HasCode(err, "NoSuchEntity") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get instance profile: %w", err)
	}
	if out == nil || out.InstanceProfile == nil || sdk.ToString(out.InstanceProfile.InstanceProfileName) != name {
		return fmt.Errorf("cannot verify instance profile")
	}
	parsed, err := arn.Parse(sdk.ToString(out.InstanceProfile.Arn))
	if err != nil || parsed.Service != "iam" || parsed.AccountID != scope.AccountID || !strings.HasPrefix(parsed.Resource, "instance-profile/") || !strings.HasSuffix(parsed.Resource, "/"+name) {
		return fmt.Errorf("instance profile does not match the reviewed account")
	}
	if len(out.InstanceProfile.Roles) != 0 {
		return fmt.Errorf("instance profile is not empty")
	}
	tags := map[string]string{}
	var marker *string
	for {
		page, err := c.ListInstanceProfileTags(ctx, &iam.ListInstanceProfileTagsInput{InstanceProfileName: sdk.String(name), Marker: marker})
		if err != nil {
			return fmt.Errorf("read instance profile tags: %w", err)
		}
		if page == nil {
			return fmt.Errorf("empty instance profile tag response")
		}
		for _, tag := range page.Tags {
			tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
		}
		if !page.IsTruncated {
			break
		}
		if page.Marker == nil || sdk.ToString(page.Marker) == sdk.ToString(marker) {
			return fmt.Errorf("invalid instance profile tag pagination")
		}
		marker = page.Marker
	}
	if !awstags.BelongsToDeployProject(tags, scope.ProjectID) {
		return fmt.Errorf("instance profile is not tagged as managed by this project")
	}
	_, err = c.DeleteInstanceProfile(ctx, &iam.DeleteInstanceProfileInput{InstanceProfileName: sdk.String(name)})
	if awsapierr.HasCode(err, "NoSuchEntity") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete instance profile: %w", err)
	}
	return nil
}
