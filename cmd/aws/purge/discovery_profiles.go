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
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"lvx-deploy/internal/cloudbootstrap"
	awstags "lvx-deploy/internal/deploy/providers/aws/tags"
	"strings"
)

type profileReader interface {
	ListInstanceProfiles(context.Context, *iam.ListInstanceProfilesInput, ...func(*iam.Options)) (*iam.ListInstanceProfilesOutput, error)
	ListInstanceProfileTags(context.Context, *iam.ListInstanceProfileTagsInput, ...func(*iam.Options)) (*iam.ListInstanceProfileTagsOutput, error)
}

func profileCandidates(ctx context.Context, projectID string, c profileReader, roles map[string]struct{}, bootstrapPresent bool) (map[string]struct{}, error) {
	found := map[string]struct{}{}
	var marker *string
	for {
		page, err := c.ListInstanceProfiles(ctx, &iam.ListInstanceProfilesInput{Marker: marker})
		if err != nil {
			return nil, fmt.Errorf("list instance profiles: %w", err)
		}
		if page == nil {
			return nil, fmt.Errorf("empty instance profile listing")
		}
		for _, profile := range page.InstanceProfiles {
			name := sdk.ToString(profile.InstanceProfileName)
			bootstrapProfile := name == cloudbootstrap.SessionInstanceProfileName(projectID)
			if !strings.HasPrefix(name, "lvx-") && !bootstrapProfile {
				continue
			}
			// Bootstrap profiles are not tagged. Stack deletion verifies the
			// stack's resource list before deleting them.
			if bootstrapProfile && bootstrapPresent {
				continue
			}
			tags := map[string]string{}
			var tagMarker *string
			for {
				out, err := c.ListInstanceProfileTags(ctx, &iam.ListInstanceProfileTagsInput{InstanceProfileName: sdk.String(name), Marker: tagMarker})
				if err != nil {
					return nil, fmt.Errorf("read instance profile tags: %w", err)
				}
				if out == nil {
					return nil, fmt.Errorf("empty profile tag response")
				}
				for _, tag := range out.Tags {
					tags[sdk.ToString(tag.Key)] = sdk.ToString(tag.Value)
				}
				if !out.IsTruncated {
					break
				}
				if out.Marker == nil || sdk.ToString(out.Marker) == sdk.ToString(tagMarker) {
					return nil, fmt.Errorf("invalid profile tag pagination")
				}
				tagMarker = out.Marker
			}
			if !awstags.BelongsToDeployProject(tags, projectID) {
				if strings.HasPrefix(name, "lvx-"+projectID+"-") || bootstrapProfile {
					found["unclassified_iam\t"+name] = struct{}{}
				}
				continue
			}
			if !strings.HasPrefix(name, "lvx-"+projectID+"-") {
				found["unclassified_iam\t"+name] = struct{}{}
				continue
			}
			if len(profile.Roles) == 0 {
				found["instance_profile\t"+name] = struct{}{}
				continue
			}
			if len(profile.Roles) == 1 {
				roleName := sdk.ToString(profile.Roles[0].RoleName)
				if roleName == name {
					if _, ok := roles["iam_role\t"+roleName]; ok {
						continue
					}
				}
			}
			found["unclassified_iam\t"+name] = struct{}{}
		}
		if !page.IsTruncated {
			break
		}
		if page.Marker == nil || sdk.ToString(page.Marker) == sdk.ToString(marker) {
			return nil, fmt.Errorf("invalid instance profile pagination")
		}
		marker = page.Marker
	}
	return found, nil
}
